// template_index.go —— 本机 nuclei 模板库的轻量索引与检索(template_search)。
//
// 机器上已经有 13k+ nuclei YAML 模板（ARTEX_TEMPLATE_DIRS 指过去即可）。没有
// 索引时，worker 只能凭记忆手搓请求；有了 template_search，拿到指纹/产品/CVE
// 后可以先找现成检测模板，把返回的 path 直接喂给 nuclei -t。
//
// 索引是词法级的：每个模板只读一遍，抽 id/name/severity/tags/CVE 编号常驻内存，
// 30 分钟 TTL。模板命中只是「有现成检测能力」的提示，不等于目标存在漏洞。
package server

import (
	"context"
	"encoding/json"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	actool "github.com/Autumn-27/norma/tool"
)

const (
	templateMaxFiles = 40000
	templateMaxHits  = 50
	templateMaxSize  = 1 << 20 // skip templates >1MB
	templateIndexTTL = 30 * time.Minute
)

type nucleiTemplate struct {
	Path     string `json:"path"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Severity string `json:"severity"`
	Tags     string `json:"tags"`
	CVEs     string `json:"cves,omitempty"`
}

type nucleiIndex struct {
	mu      sync.Mutex
	dirsKey string
	builtAt time.Time
	items   []nucleiTemplate
}

var nucleiIdx nucleiIndex

// templateDirs returns the configured nuclei template roots (existing dirs only).
func templateDirs() []string {
	var out []string
	for _, d := range filepath.SplitList(os.Getenv("ARTEX_TEMPLATE_DIRS")) {
		d = strings.TrimSpace(d)
		if d == "" {
			continue
		}
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			out = append(out, d)
		}
	}
	return out
}

var (
	tplIDRe       = regexp.MustCompile(`(?m)^id:\s*["']?([A-Za-z0-9_.\-]+)`)
	tplNameRe     = regexp.MustCompile(`(?m)^\s{1,8}name:\s*["']?([^"'\n]+?)["']?\s*$`)
	tplSeverityRe = regexp.MustCompile(`(?m)^\s{1,8}severity:\s*["']?([A-Za-z]+)`)
	tplTagsRe     = regexp.MustCompile(`(?m)^\s{1,8}tags:\s*["']?([^"'\n]+?)["']?\s*$`)
	tplCVEIDRe    = regexp.MustCompile(`(?i)CVE-\d{4}-\d{4,}`)
)

// parseNucleiTemplate extracts the searchable fields from one template body.
// Line regexes (not a YAML decoder) keep a 13k-file scan at ~1s and tolerate the
// slightly non-strict YAML found in custom templates.
func parseNucleiTemplate(path string, body []byte) (nucleiTemplate, bool) {
	m := tplIDRe.FindSubmatch(body)
	if m == nil {
		return nucleiTemplate{}, false
	}
	t := nucleiTemplate{Path: path, ID: strings.TrimSpace(string(m[1]))}
	if n := tplNameRe.FindSubmatch(body); n != nil {
		t.Name = strings.TrimSpace(string(n[1]))
	}
	if s := tplSeverityRe.FindSubmatch(body); s != nil {
		t.Severity = strings.ToLower(strings.TrimSpace(string(s[1])))
	}
	if g := tplTagsRe.FindSubmatch(body); g != nil {
		t.Tags = strings.TrimSpace(string(g[1]))
	}
	if cves := tplCVEIDRe.FindAllString(string(body), -1); len(cves) > 0 {
		seen := map[string]bool{}
		var uniq []string
		for _, c := range cves {
			u := strings.ToUpper(c)
			if !seen[u] {
				seen[u] = true
				uniq = append(uniq, u)
			}
		}
		sort.Strings(uniq)
		t.CVEs = strings.Join(uniq, ",")
	}
	return t, true
}

// templateItems returns the cached template index, rebuilding when the configured
// dirs change or the TTL lapses.
func templateItems(dirs []string) []nucleiTemplate {
	key := strings.Join(dirs, "|")
	nucleiIdx.mu.Lock()
	defer nucleiIdx.mu.Unlock()
	if nucleiIdx.items != nil && nucleiIdx.dirsKey == key && time.Since(nucleiIdx.builtAt) < templateIndexTTL {
		return nucleiIdx.items
	}
	start := time.Now()
	var items []nucleiTemplate
	for _, root := range dirs {
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || len(items) >= templateMaxFiles {
				return nil
			}
			if d.IsDir() {
				if strings.HasPrefix(d.Name(), ".") {
					return filepath.SkipDir
				}
				return nil
			}
			switch strings.ToLower(filepath.Ext(path)) {
			case ".yaml", ".yml":
			default:
				return nil
			}
			body, rerr := os.ReadFile(path)
			if rerr != nil || len(body) == 0 || len(body) > templateMaxSize {
				return nil
			}
			if t, ok := parseNucleiTemplate(path, body); ok {
				items = append(items, t)
			}
			return nil
		})
		if len(items) >= templateMaxFiles {
			break
		}
	}
	nucleiIdx.items = items
	nucleiIdx.dirsKey = key
	nucleiIdx.builtAt = time.Now()
	log.Printf("[template] 索引 %d 个 nuclei 模板（%s），耗时 %v", len(items), key, time.Since(start).Round(time.Millisecond))
	return items
}

func severityRank(s string) int {
	switch strings.ToLower(s) {
	case "critical":
		return 0
	case "high":
		return 1
	case "medium":
		return 2
	case "low":
		return 3
	case "info":
		return 4
	}
	return 5
}

// templateScore ranks one template against the query terms.
func templateScore(t *nucleiTemplate, terms []string) int {
	id := strings.ToLower(t.ID)
	name := strings.ToLower(t.Name)
	tags := strings.ToLower(t.Tags)
	cves := strings.ToLower(t.CVEs)
	score, matched := 0, 0
	for _, term := range terms {
		hit := 0
		if strings.Contains(cves, term) {
			hit += 15
		}
		if strings.Contains(id, term) {
			hit += 12
		}
		if strings.Contains(name, term) {
			hit += 8
		}
		if strings.Contains(tags, term) {
			hit += 6
		}
		if hit > 0 {
			matched++
			score += hit
		}
	}
	if matched == 0 {
		return 0
	}
	if matched == len(terms) {
		score += 10 // whole-query match beats scattered single-term matches
	}
	return score
}

// searchTemplates ranks templates by query terms, optionally filtering severity.
func searchTemplates(query, severity string, limit int) (hits []nucleiTemplate, total, indexed int, dirs []string) {
	dirs = templateDirs()
	if len(dirs) == 0 {
		return nil, 0, 0, nil
	}
	items := templateItems(dirs)
	if limit <= 0 || limit > templateMaxHits {
		limit = 15
	}
	terms := knowledgeTerms(query)
	sev := strings.ToLower(strings.TrimSpace(severity))
	type scored struct {
		t     nucleiTemplate
		score int
	}
	var out []scored
	for _, it := range items {
		if sev != "" && sev != "all" && !strings.EqualFold(it.Severity, sev) {
			continue
		}
		if len(terms) == 0 {
			out = append(out, scored{it, 0})
			continue
		}
		if sc := templateScore(&it, terms); sc > 0 {
			out = append(out, scored{it, sc})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].score != out[j].score {
			return out[i].score > out[j].score
		}
		ri, rj := severityRank(out[i].t.Severity), severityRank(out[j].t.Severity)
		if ri != rj {
			return ri < rj
		}
		return out[i].t.ID < out[j].t.ID
	})
	total = len(out)
	if len(out) > limit {
		out = out[:limit]
	}
	hits = make([]nucleiTemplate, 0, len(out))
	for _, s := range out {
		hits = append(hits, s.t)
	}
	return hits, total, len(items), dirs
}

// templateTools returns the nuclei template search tool (read-only; bound to
// worker + planner by default).
func (s *Server) templateTools() []actool.CoreTool {
	return []actool.CoreTool{toolTemplateSearch()}
}

// seedTemplateTools seeds template_search into the tools table.
func (s *Server) seedTemplateTools() {
	if s.m == nil || s.m.pg == nil {
		return
	}
	bindings, _ := json.Marshal([]string{"worker", "planner"})
	for _, t := range s.templateTools() {
		schema, _ := json.Marshal(t.InputSchema())
		if err := s.m.PG().SeedTool(t.Name(), t.Description(), schema, bindings); err != nil {
			log.Printf("[tools] seed %s 失败: %v", t.Name(), err)
		}
	}
}

// toolTemplateSearch 检索本机 nuclei 模板库。
func toolTemplateSearch() actool.CoreTool {
	return roTool("template_search",
		"【模板检索】检索本机 nuclei 模板库（1.3 万+ 现成检测模板），按 id/名称/tags/CVE 编号/产品关键词匹配，返回模板绝对路径。\n"+
			"用途：拿到指纹（产品/版本/中间件）或怀疑某类漏洞（CVE、注入、RCE、默认口令…）时，先搜有没有现成模板；"+
			"命中后直接把 path 传给 nuclei 验证：`nuclei -t <path> -u <target>`（批量用 -l），带需要认证/带外的模板按模板要求补参数。\n"+
			"⚠️ 命中模板只代表「本机有现成检测能力」，不代表目标存在该漏洞；必须实际跑出结果并复现证据才能 report_finding。\n"+
			"query 留空 + severity（如 critical）可按严重度浏览；query 支持 CVE-2021-44228、log4j、tomcat、shiro 之类的关键词。",
		objSchema(map[string]any{
			"query":    map[string]any{"type": "string", "description": "关键词：CVE 编号、产品名、漏洞类（rce/sqli/lfi/ssrf…）、模板 id"},
			"severity": map[string]any{"type": "string", "description": "可选严重度过滤：critical / high / medium / low / info"},
			"limit":    map[string]any{"type": "integer", "description": "返回条数上限（默认 15，最大 50）"},
		}),
		func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			var a struct {
				Query    string `json:"query"`
				Severity string `json:"severity"`
				Limit    int    `json:"limit"`
			}
			_ = json.Unmarshal(in, &a)
			if strings.TrimSpace(a.Query) == "" && strings.TrimSpace(a.Severity) == "" {
				return actool.Errorf("query 与 severity 至少给一个：query 用 CVE 编号/产品名/漏洞类关键词，或只给 severity 浏览该级别模板"), nil
			}
			hits, total, indexed, dirs := searchTemplates(a.Query, a.Severity, a.Limit)
			if len(dirs) == 0 {
				return actool.Errorf("未配置 nuclei 模板目录：设置环境变量 ARTEX_TEMPLATE_DIRS=<模板根目录>（可用分号分隔多个）后重启服务"), nil
			}
			return jsonResult(map[string]any{
				"query":     a.Query,
				"severity":  a.Severity,
				"indexed":   indexed,
				"total":     total,
				"returned":  len(hits),
				"dirs":      dirs,
				"templates": hits,
				"usage":     "命中模板直接验证：nuclei -t <path> -u <target>（批量 -l targets.txt）；跑出结果并复现证据后才能 report_finding。",
			})
		})
}
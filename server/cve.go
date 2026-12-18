// cve.go 实现「CVE 公开漏洞库」这一级能力（对标组 · Agent 配置 → CVE 漏洞库）：
//
//  1. 本地镜像的 REST 接口（列表/检索/详情/删除/从 NVD 拉取导入），给前端页面用；
//  2. 一个只读 host 工具 lookup_cve，绑给 worker / planner，让 agent 打站时把
//     指纹（product/version）与公开漏洞做匹配。
//
// 重要边界：工具返回的是「可疑公开漏洞（假设）」，不是已确认漏洞。worker 提示词
// 明确要求：只有本次真实触发并拿到可复现证据才算 finding，单纯版本/CVE 匹配只能
// 记为 inferred 事实。这里因此不执行任何验证逻辑，只做信息匹配。
package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Autumn-27/artex/db"
	actool "github.com/Autumn-27/norma/tool"
)

const nvdAPIBase = "https://services.nvd.nist.gov/rest/json/cves/2.0"

// nvdMu 把 NVD 请求串行化，避免无 key 时并发把 5 次/30 秒的配额打穿。
var nvdMu sync.Mutex

// nvdMinGap 是两次 NVD 请求的最小间隔（无 API key 时官方限速 5 次/30 秒）。
var nvdMinGap = 6500 * time.Millisecond

var nvdLastCall time.Time

// ---- NVD 响应结构（只取需要的字段） ----

type nvdResponse struct {
	TotalResults    int `json:"totalResults"`
	Vulnerabilities []struct {
		CVE nvdCVE `json:"cve"`
	} `json:"vulnerabilities"`
}

type nvdCVE struct {
	ID           string `json:"id"`
	Published    string `json:"published"`
	LastModified string `json:"lastModified"`
	Descriptions []struct {
		Lang  string `json:"lang"`
		Value string `json:"value"`
	} `json:"descriptions"`
	Metrics struct {
		V31 []nvdMetric `json:"cvssMetricV31"`
		V30 []nvdMetric `json:"cvssMetricV30"`
		V2  []nvdMetric `json:"cvssMetricV2"`
	} `json:"metrics"`
	Configurations []struct {
		Nodes []struct {
			CPEMatch []struct {
				Criteria   string `json:"criteria"`
				Vulnerable bool   `json:"vulnerable"`
			} `json:"cpeMatch"`
		} `json:"nodes"`
	} `json:"configurations"`
	References []struct {
		URL string `json:"url"`
	} `json:"references"`
}

type nvdMetric struct {
	CVSSData struct {
		BaseScore    float64 `json:"baseScore"`
		BaseSeverity string  `json:"baseSeverity"`
	} `json:"cvssData"`
	BaseSeverity string `json:"baseSeverity"`
}

// toEntry 把 NVD 的一条 cve 转成本地库记录。
func (c nvdCVE) toEntry() *db.CVEEntry {
	e := &db.CVEEntry{CVEID: c.ID, Source: "nvd"}
	for _, d := range c.Descriptions {
		if strings.EqualFold(d.Lang, "en") {
			e.Description = d.Value
			break
		}
	}
	if e.Description == "" && len(c.Descriptions) > 0 {
		e.Description = c.Descriptions[0].Value
	}
	if t, ok := parseNVDTime(c.Published); ok {
		e.Published = &t
	}
	if t, ok := parseNVDTime(c.LastModified); ok {
		e.LastModified = &t
	}
	// 评分优先级：v3.1 > v3.0 > v2。
	for _, group := range [][]nvdMetric{c.Metrics.V31, c.Metrics.V30, c.Metrics.V2} {
		if len(group) == 0 {
			continue
		}
		e.CVSSScore = group[0].CVSSData.BaseScore
		e.Severity = strings.ToUpper(group[0].CVSSData.BaseSeverity)
		if e.Severity == "" {
			e.Severity = strings.ToUpper(group[0].BaseSeverity)
		}
		break
	}
	seen := map[string]bool{}
	for _, cfg := range c.Configurations {
		for _, n := range cfg.Nodes {
			for _, m := range n.CPEMatch {
				if m.Criteria == "" || seen[m.Criteria] {
					continue
				}
				seen[m.Criteria] = true
				e.CPE = append(e.CPE, m.Criteria)
			}
		}
	}
	for _, r := range c.References {
		if r.URL != "" {
			e.Refs = append(e.Refs, r.URL)
		}
	}
	if b, err := json.Marshal(c); err == nil {
		e.Raw = b
	}
	return e
}

// parseNVDTime 解析 NVD 的时间戳（"2006-01-02T15:04:05.999" 或带 Z 的形式）。
func parseNVDTime(s string) (time.Time, bool) {
	for _, layout := range []string{
		"2006-01-02T15:04:05.999", time.RFC3339, "2006-01-02T15:04:05",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// nvdGet 发一次带限速的 NVD 请求并解出结果。
func nvdGet(ctx context.Context, query url.Values, apiKey string) (*nvdResponse, error) {
	nvdMu.Lock()
	if wait := nvdMinGap - time.Since(nvdLastCall); wait > 0 {
		time.Sleep(wait)
	}
	nvdLastCall = time.Now()
	nvdMu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, nvdAPIBase+"?"+query.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "ARTEX/2.2 CVE-mirror")
	if strings.TrimSpace(apiKey) != "" {
		req.Header.Set("apiKey", strings.TrimSpace(apiKey))
	}
	client := &http.Client{Timeout: 45 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 24<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("NVD 返回 %d: %s", resp.StatusCode, clipText(string(body), 300))
	}
	var out nvdResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("解析 NVD 响应失败: %w", err)
	}
	return &out, nil
}

func clipText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// nvdAPIKey 从设置里读可选的 NVD API key（提高限速配额）。
func (s *Server) nvdAPIKey() string {
	if s.m == nil || s.m.pg == nil {
		return ""
	}
	v, _, err := s.m.pg.GetSetting("cve.nvd_api_key")
	if err != nil {
		return ""
	}
	return v
}

// ---- REST handlers ----

// pgListCVE 返回本地镜像的分页列表（支持关键字/产品/严重度筛选）。
func (s *Server) pgListCVE(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	q := r.URL.Query()
	entries, total, err := pg.SearchCVEs(db.CVEFilter{
		Keyword:  q.Get("q"),
		Product:  q.Get("product"),
		Severity: q.Get("severity"),
		Sort:     q.Get("sort"),
		Limit:    atoiDefault(q.Get("size"), 50),
		Offset:   atoiDefault(q.Get("offset"), 0),
	})
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	totalAll, _ := pg.CVECount()
	writeJSON(w, 200, map[string]any{"entries": entries, "total": total, "mirror_total": totalAll})
}

// pgGetCVE 返回单条详情（本地没有则尝试在线补全一条）。
func (s *Server) pgGetCVE(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeErr(w, 400, "缺少 cve id")
		return
	}
	entry, err := pg.GetCVE(id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if entry == nil {
		// 本地没有 → 现场向 NVD 取一条并落库（页面点开详情时的按需补全）。
		ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
		defer cancel()
		resp, ferr := nvdGet(ctx, url.Values{"cveId": {id}}, s.nvdAPIKey())
		if ferr != nil {
			writeErr(w, 404, "本地无此记录，在线补全失败："+ferr.Error())
			return
		}
		for _, v := range resp.Vulnerabilities {
			e := v.CVE.toEntry()
			if err := pg.UpsertCVE(e); err != nil {
				writeErr(w, 500, err.Error())
				return
			}
			entry = e
			break
		}
		if entry == nil {
			writeErr(w, 404, "NVD 中未找到该 CVE")
			return
		}
	}
	writeJSON(w, 200, entry)
}

type cveImportReq struct {
	// 三种取数方式任选其一（优先级：cve_ids > product > keyword），
	// Latest=true 时改为按发布日期区间取最新一批。
	CVEIDs        []string `json:"cve_ids"`
	Product       string   `json:"product"`    // 产品名，如 log4j / nginx
	Version       string   `json:"version"`    // 可选版本，用于 virtualMatchString
	Keyword       string   `json:"keyword"`    // 关键字全文检索
	Severity      string   `json:"severity"`   // 仅保留该严重度（可选）
	MaxResults    int      `json:"max_results"`// 单次最多导入条数，默认 50，上限 2000
	PublishedFrom string   `json:"published_from"` // YYYY-MM-DD（可选）
	PublishedTo   string   `json:"published_to"`
	Latest        bool     `json:"latest"` // 按发布时间倒序取最近的一批
	Days          int      `json:"days"`   // 配合 Latest：最近 N 天，默认 7，上限 120
}

// pgImportCVE 从 NVD 拉取并写入本地镜像，返回本次导入条数。
func (s *Server) pgImportCVE(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	var req cveImportReq
	if err := decode(r, &req); err != nil {
		writeErr(w, 400, "请求体解析失败: "+err.Error())
		return
	}
	maxN := req.MaxResults
	if maxN <= 0 {
		maxN = 50
	}
	if maxN > 2000 {
		maxN = 2000
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	// latest：按「最近 N 天发布」拉一批最新的，页面第一次打开就能看到最新漏洞。
	if req.Latest {
		days := req.Days
		if days <= 0 {
			days = 7
		}
		if days > 120 {
			days = 120
		}
		now := time.Now().UTC()
		req.PublishedFrom = now.AddDate(0, 0, -days).Format("2006-01-02")
		req.PublishedTo = now.Format("2006-01-02")
	}

	var collected []*db.CVEEntry

	switch {
	case len(req.CVEIDs) > 0:
		for _, id := range req.CVEIDs {
			id = strings.TrimSpace(id)
			if id == "" {
				continue
			}
			resp, err := nvdGet(ctx, url.Values{"cveId": {id}}, s.nvdAPIKey())
			if err != nil {
				log.Printf("[cve] 导入 %s 失败: %v", id, err)
				continue
			}
			for _, v := range resp.Vulnerabilities {
				collected = append(collected, v.CVE.toEntry())
			}
		}
	case strings.TrimSpace(req.Product) != "":
		// virtualMatchString 支持只给厂商/产品前缀，NVD 会按版本区间展开。
		match := "cpe:2.3:a:" + strings.ToLower(strings.TrimSpace(req.Product))
		if v := strings.TrimSpace(req.Version); v != "" {
			match += ":" + v
		}
		// NVD 要求 CPE 必须写全 13 段，缺失部分用 * 补齐。
		match = padCPE(match)
		collected = s.collectNVD(ctx, url.Values{
			"virtualMatchString": {match},
		}, maxN)
	case strings.TrimSpace(req.Keyword) != "":
		collected = s.collectNVD(ctx, url.Values{
			"keywordSearch": {strings.TrimSpace(req.Keyword)},
		}, maxN)
	case req.Latest:
		q := url.Values{"resultsPerPage": {"2000"}}
		if from, ok := parseDateOnly(req.PublishedFrom); ok {
			q.Set("pubStartDate", from.Format("2006-01-02T15:04:05.000")+"Z")
		}
		if to, ok := parseDateOnly(req.PublishedTo); ok {
			q.Set("pubEndDate", to.Add(24*time.Hour).Format("2006-01-02T15:04:05.000")+"Z")
		}
		collected = s.collectNVD(ctx, q, maxN)
	default:
		writeErr(w, 400, "需要 cve_ids / product / keyword 之一")
		return
	}

	// 可选日期区间与严重度过滤（本地过滤，避免把 NVD 查询条件拼得过碎）。
	if from, ok := parseDateOnly(req.PublishedFrom); ok {
		collected = filterByDate(collected, from, true)
	}
	if to, ok := parseDateOnly(req.PublishedTo); ok {
		collected = filterByDate(collected, to, false)
	}
	if sev := strings.TrimSpace(req.Severity); sev != "" && !strings.EqualFold(sev, "all") {
		kept := collected[:0]
		for _, e := range collected {
			if strings.EqualFold(e.Severity, sev) {
				kept = append(kept, e)
			}
		}
		collected = kept
	}
	if len(collected) > maxN {
		collected = collected[:maxN]
	}

	if err := pg.UpsertCVEs(collected); err != nil {
		writeErr(w, 500, "写库失败: "+err.Error())
		return
	}
	total, _ := pg.CVECount()
	writeJSON(w, 200, map[string]any{"imported": len(collected), "mirror_total": total})
}

// collectNVD 按 query 翻页收集，最多 maxN 条。NVD 单页上限 2000。
func (s *Server) collectNVD(ctx context.Context, query url.Values, maxN int) []*db.CVEEntry {
	var out []*db.CVEEntry
	perPage := 2000
	if maxN < perPage {
		perPage = maxN
	}
	start := 0
	for len(out) < maxN {
		query.Set("resultsPerPage", strconv.Itoa(perPage))
		query.Set("startIndex", strconv.Itoa(start))
		resp, err := nvdGet(ctx, query, s.nvdAPIKey())
		if err != nil {
			log.Printf("[cve] NVD 查询失败(start=%d): %v", start, err)
			break
		}
		for _, v := range resp.Vulnerabilities {
			out = append(out, v.CVE.toEntry())
			if len(out) >= maxN {
				break
			}
		}
		start += len(resp.Vulnerabilities)
		if len(resp.Vulnerabilities) == 0 || start >= resp.TotalResults {
			break
		}
	}
	return out
}

// pgDeleteCVE 删除一条本地记录。
func (s *Server) pgDeleteCVE(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	n, err := pg.DeleteCVE(r.PathValue("id"))
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"deleted": n})
}

// pgCVESettings 读写 NVD API key（可选，用于提高限速）。
func (s *Server) pgCVESettings(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	if r.Method == http.MethodPost {
		var body struct {
			NVDAPIKey string `json:"nvd_api_key"`
		}
		if err := decode(r, &body); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		if err := pg.SetSetting("cve.nvd_api_key", strings.TrimSpace(body.NVDAPIKey)); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
	}
	key := s.nvdAPIKey()
	masked := ""
	if key != "" {
		masked = key[:min(len(key), 4)] + strings.Repeat("*", 8)
	}
	total, _ := pg.CVECount()
	writeJSON(w, 200, map[string]any{"nvd_api_key_masked": masked, "has_api_key": key != "", "mirror_total": total})
}

// ---- agent 工具 ----

// cveTools 返回 CVE 查询工具（只读，默认绑 worker + planner）。
func (s *Server) cveTools() []actool.CoreTool {
	return []actool.CoreTool{s.toolLookupCVE()}
}

// seedCVETools 把 lookup_cve seed 进 tools 表，默认绑 worker + planner。
func (s *Server) seedCVETools() {
	if s.m == nil || s.m.pg == nil {
		return
	}
	bindings, _ := json.Marshal([]string{"worker", "planner"})
	for _, t := range s.cveTools() {
		schema, _ := json.Marshal(t.InputSchema())
		if err := s.m.PG().SeedTool(t.Name(), t.Description(), schema, bindings); err != nil {
			log.Printf("[tools] seed %s 失败: %v", t.Name(), err)
		}
	}
}

// toolLookupCVE 让 agent 按产品/版本/CVE id 查公开漏洞。
// 返回的是「候选公开漏洞（假设）」——是否成立必须由 worker 实际触发验证。
func (s *Server) toolLookupCVE() actool.CoreTool {
	return roTool("lookup_cve",
		"【公开漏洞匹配】按产品/版本/CVE 编号查询本地 CVE 镜像库（来源 NVD），返回候选公开漏洞（含 CVSS、严重度、CPE、参考链接）。\n"+
			"用途：拿到指纹（product/version、技术栈、中间件版本）后，快速找该版本已知的公开漏洞，作为后续验证的【假设清单】。\n"+
			"⚠️ 结果只是【假设】，不是已确认漏洞：命中 CVE 不能直接 report_finding；必须按漏洞实际触发（构造请求/命令）并拿到可复现证据才算数，"+
			"否则用 record_fact 记一条 inferred 事实（含嫌疑点与为何未验证）交给规划者。\n"+
			"本地镜像没命中时会自动向 NVD 在线补全一次（有频率限制，别循环刷）。",
		objSchema(map[string]any{
			"product": map[string]any{"type": "string", "description": "产品名（如 log4j / nginx / spring / apache httpd），命中 CPE 产品段"},
			"version": map[string]any{"type": "string", "description": "版本号（如 2.14.1 / 8.2.0）；给出时只保留与该版本相关的记录"},
			"keyword": map[string]any{"type": "string", "description": "关键字（描述全文匹配，如 \"deserialization\"、\"SQL injection\"）"},
			"cve_id":  map[string]any{"type": "string", "description": "直接查某个 CVE 编号（如 CVE-2021-44228）"},
			"limit":   map[string]any{"type": "integer", "description": "返回条数上限（默认 20，最大 100）"},
		}),
		func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			if s.m == nil || s.m.pg == nil {
				return actool.Errorf("CVE 库未初始化(数据库未连接)"), nil
			}
			var a struct {
				Product string `json:"product"`
				Version string `json:"version"`
				Keyword string `json:"keyword"`
				CVEID   string `json:"cve_id"`
				Limit   int    `json:"limit"`
			}
			_ = json.Unmarshal(in, &a)
			limit := a.Limit
			if limit <= 0 || limit > 100 {
				limit = 20
			}

			// 直接按 CVE 编号查：本地没有就现场补全一条。
			if id := strings.TrimSpace(a.CVEID); id != "" {
				e, err := s.m.pg.GetCVE(id)
				if err != nil {
					return actool.Errorf("查询失败: " + err.Error()), nil
				}
				if e == nil {
					rctx, cancel := context.WithTimeout(ctx, 40*time.Second)
					defer cancel()
					resp, ferr := nvdGet(rctx, url.Values{"cveId": {id}}, s.nvdAPIKey())
					if ferr == nil {
						for _, v := range resp.Vulnerabilities {
							cand := v.CVE.toEntry()
							_ = s.m.pg.UpsertCVE(cand)
							e = cand
							break
						}
					}
				}
				if e == nil {
					return jsonResult(map[string]any{
						"found": false, "cve_id": id,
						"note": "本地镜像与 NVD 均未找到该 CVE；请核对编号。",
					})
				}
				return jsonResult(map[string]any{"found": true, "entry": e, "hypothesis_only": true})
			}

			entries, total, err := s.m.pg.SearchCVEs(db.CVEFilter{
				Keyword: strings.TrimSpace(a.Keyword),
				Product: strings.TrimSpace(a.Product),
				Limit:   limit,
			})
			if err != nil {
				return actool.Errorf("查询失败: " + err.Error()), nil
			}

			// 版本过滤：CPE 里带版本段的优先保留；版本全为 * 的通用记录也保留
			// （它们常常仍然适用于该版本，交由 agent 自行判断）。
			if v := strings.TrimSpace(a.Version); v != "" {
				filtered := make([]*db.CVEEntry, 0, len(entries))
				for _, e := range entries {
					if cpeVersionRelevant(e.CPE, v) || !cpeHasVersion(e.CPE) {
						filtered = append(filtered, e)
					}
				}
				if len(filtered) > 0 {
					entries = filtered
				}
			}

			if len(entries) == 0 {
				// 本地镜像未命中 → 用产品名在线补全一次（最多 50 条），再查一遍。
				if p := strings.TrimSpace(a.Product); p != "" {
					rctx, cancel := context.WithTimeout(ctx, 90*time.Second)
					defer cancel()
					match := padCPE("cpe:2.3:a:" + strings.ToLower(p))
					got := s.collectNVD(rctx, url.Values{"virtualMatchString": {match}}, 50)
					if len(got) > 0 {
						_ = s.m.pg.UpsertCVEs(got)
						entries, total, _ = s.m.pg.SearchCVEs(db.CVEFilter{
							Keyword: strings.TrimSpace(a.Keyword), Product: p, Limit: limit,
						})
					}
				}
			}

			out := make([]map[string]any, 0, len(entries))
			for _, e := range entries {
				out = append(out, map[string]any{
					"cve_id": e.CVEID, "severity": e.Severity, "cvss": e.CVSSScore,
					"description": clipText(e.Description, 500),
					"published":   e.Published, "cpe": e.CPE, "refs": e.Refs,
				})
			}
			return jsonResult(map[string]any{
				"query": map[string]any{
					"product": a.Product, "version": a.Version,
					"keyword": a.Keyword,
				},
				"total":          total,
				"returned":       len(out),
				"entries":        out,
				"hypothesis_only": true,
				"discipline": "以上均为公开漏洞信息（假设）。只有实际触发并拿到可复现证据才能 report_finding；" +
					"仅版本匹配请用 record_fact 记为 inferred 事实并说明未验证原因。",
			})
		})
}

// padCPE 把 CPE 串补齐到 13 段（NVD 要求写全，缺的用 * 填）。
func padCPE(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "cpe:2.3:") {
		parts := strings.Split(s, ":")
		for len(parts) < 13 {
			parts = append(parts, "*")
		}
		return strings.Join(parts[:13], ":")
	}
	return s
}

// cpeHasVersion 判断 CPE 列表里是否有带具体版本段的记录。
func cpeHasVersion(cpes []string) bool {
	for _, c := range cpes {
		parts := strings.Split(c, ":")
		// cpe:2.3:a:vendor:product:VERSION:...
		if len(parts) > 5 && parts[5] != "*" && parts[5] != "-" {
			return true
		}
	}
	return false
}

// cpeVersionRelevant 判断 CPE 是否与给定版本相关（版本段精确匹配，或 NVD 用范围
// 表示时为 * 已由调用方兜底；这里只做前缀/等值判断，够 agent 粗筛）。
func cpeVersionRelevant(cpes []string, version string) bool {
	v := strings.ToLower(strings.TrimSpace(version))
	for _, c := range cpes {
		parts := strings.Split(c, ":")
		if len(parts) <= 5 {
			continue
		}
		pv := strings.ToLower(parts[5])
		if pv == "" || pv == "*" || pv == "-" {
			continue
		}
		if pv == v || strings.HasPrefix(v, pv) || strings.HasPrefix(pv, v) {
			return true
		}
	}
	return false
}

// parseDateOnly 解析 YYYY-MM-DD。
func parseDateOnly(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// filterByDate 按发布日期上/下界过滤。upper=true 表示只保留 >= d 的记录。
func filterByDate(in []*db.CVEEntry, d time.Time, lower bool) []*db.CVEEntry {
	out := in[:0]
	for _, e := range in {
		if e.Published == nil {
			continue
		}
		if lower && e.Published.Before(d) {
			continue
		}
		if !lower && e.Published.After(d.Add(24*time.Hour)) {
			continue
		}
		out = append(out, e)
	}
	return out
}

// parseDateOnly 解析 YYYY-MM-DD。

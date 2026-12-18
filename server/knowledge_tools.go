// knowledge_tools.go exposes the operator's offline knowledge corpora
// (hacktricks / PayloadsAllTheThings / WSTG / vulhub / ... on disk) as a
// searchable tool. This is deliberately lexical (substring scan with a time and
// byte budget), not a vector index: the point is to make the 1GB+ already on the
// machine reachable at the moment of need, with zero indexing infrastructure.
//
// Dirs come from ARTEX_KNOWLEDGE_DIRS (path-list). Unset → the tool explains how
// to enable it.
package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Autumn-27/norma/permission"
	actool "github.com/Autumn-27/norma/tool"
)

const (
	knowledgeMaxFiles    = 60000
	knowledgeMaxFileSize = 2 << 20 // skip files >2MB
	knowledgeMaxBytes    = 512 << 20
	knowledgeMaxDuration = 5 * time.Second
	knowledgeIndexTTL    = 10 * time.Minute
	knowledgeMaxHits     = 20
)

type knowledgeHit struct {
	Path    string `json:"path"`
	Line    int    `json:"line"`
	Snippet string `json:"snippet"`
	Score   int    `json:"score"`
}

type knowledgeIndex struct {
	mu      sync.Mutex
	dirsKey string
	files   []string
	builtAt time.Time
}

var knowledgeIdx knowledgeIndex

// knowledgeDirs returns the configured corpus roots (existing dirs only).
func knowledgeDirs() []string {
	var out []string
	for _, d := range filepath.SplitList(os.Getenv("ARTEX_KNOWLEDGE_DIRS")) {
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

// knowledgeFiles returns a cached list of searchable text files under dirs.
func knowledgeFiles(dirs []string) []string {
	key := strings.Join(dirs, "|")
	knowledgeIdx.mu.Lock()
	defer knowledgeIdx.mu.Unlock()
	if knowledgeIdx.files != nil && knowledgeIdx.dirsKey == key && time.Since(knowledgeIdx.builtAt) < knowledgeIndexTTL {
		return knowledgeIdx.files
	}
	var files []string
	for _, root := range dirs {
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || len(files) >= knowledgeMaxFiles {
				return nil
			}
			if d.IsDir() {
				name := d.Name()
				if name == ".git" || name == "node_modules" || name == ".svn" {
					return filepath.SkipDir
				}
				return nil
			}
			switch strings.ToLower(filepath.Ext(path)) {
			case ".md", ".markdown", ".txt", ".rst", ".html", ".htm":
				files = append(files, path)
			}
			return nil
		})
		if len(files) >= knowledgeMaxFiles {
			break
		}
	}
	knowledgeIdx.files = files
	knowledgeIdx.dirsKey = key
	knowledgeIdx.builtAt = time.Now()
	log.Printf("[knowledge] 索引 %d 个文本文件（%s）", len(files), key)
	return files
}

// searchKnowledge scans the corpora and returns the best hits under a fixed time
// and byte budget. It never fails hard on unreadable files.
func searchKnowledge(query string, limit int) []knowledgeHit {
	dirs := knowledgeDirs()
	if len(dirs) == 0 || strings.TrimSpace(query) == "" {
		return nil
	}
	if limit <= 0 || limit > knowledgeMaxHits {
		limit = 10
	}
	terms := knowledgeTerms(query)
	if len(terms) == 0 {
		return nil
	}
	full := strings.ToLower(strings.TrimSpace(query))
	files := knowledgeFiles(dirs)
	start := time.Now()
	var budget int64
	hits := make([]knowledgeHit, 0, 32)
	for _, path := range files {
		if time.Since(start) > knowledgeMaxDuration || budget > knowledgeMaxBytes {
			break
		}
		st, err := os.Stat(path)
		if err != nil || st.Size() > knowledgeMaxFileSize {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		budget += int64(len(data))
		text := string(data)
		lower := strings.ToLower(text)
		score := 0
		if i := strings.Index(lower, full); i >= 0 {
			score = 30
			hits = append(hits, makeKnowledgeHit(path, text, lower[:i], i, score))
		}
		matched := 0
		best := -1
		for _, t := range terms {
			if i := strings.Index(lower, t); i >= 0 {
				matched++
				if best < 0 || i < best {
					best = i
				}
			}
		}
		if matched == 0 {
			continue
		}
		score = matched * 5
		if best >= 0 {
			h := makeKnowledgeHit(path, text, lower[:best], best, score)
			if !containsPath(hits, h.Path) {
				hits = append(hits, h)
			}
		}
		if len(hits) > 200 {
			break
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].Path < hits[j].Path
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits
}

func containsPath(hits []knowledgeHit, p string) bool {
	for _, h := range hits {
		if h.Path == p {
			return true
		}
	}
	return false
}

// makeKnowledgeHit builds one hit; prefix ends right before the match byte.
func makeKnowledgeHit(path, text, prefix string, byteIdx, score int) knowledgeHit {
	line := 1 + strings.Count(prefix, "\n")
	runeBefore := len([]rune(prefix))
	runes := []rune(text)
	start := runeBefore - 80
	if start < 0 {
		start = 0
	}
	end := runeBefore + 160
	if end > len(runes) {
		end = len(runes)
	}
	snippet := strings.Join(strings.Fields(string(runes[start:end])), " ")
	if !utf8.ValidString(snippet) {
		snippet = strings.ToValidUTF8(snippet, "?")
	}
	if start > 0 {
		snippet = "…" + snippet
	}
	if end < len(runes) {
		snippet += "…"
	}
	return knowledgeHit{Path: path, Line: line, Snippet: snippet, Score: score}
}

// knowledgeTerms splits the query; CJK strings also produce bigrams so a longer
// Chinese phrase can match corpus text that contains only part of it.
func knowledgeTerms(query string) []string {
	query = strings.ToLower(strings.TrimSpace(query))
	fields := strings.FieldsFunc(query, func(r rune) bool {
		switch r {
		case ' ', '\t', '\n', ',', '，', ';', '；', '、', '/', '|', '(', ')', '（', '）':
			return true
		}
		return false
	})
	seen := map[string]bool{}
	var out []string
	add := func(t string) {
		if len([]rune(t)) < 2 || seen[t] {
			return
		}
		seen[t] = true
		out = append(out, t)
	}
	isCJK := func(r rune) bool { return r >= 0x2E80 }
	for _, f := range fields {
		add(f)
		// Bigrams are a CJK segmentation device ("文件上传" → 文件/件上/上传).
		// Applying them to ASCII ("shiro" → sh/hi/ir/ro) matches nearly every
		// document — English words stay whole.
		rs := []rune(f)
		for i := 0; i < len(rs); {
			if !isCJK(rs[i]) {
				i++
				continue
			}
			j := i
			for j < len(rs) && isCJK(rs[j]) {
				j++
			}
			if seg := rs[i:j]; len(seg) > 2 {
				for k := 0; k+1 < len(seg); k++ {
					add(string(seg[k : k+2]))
				}
			}
			i = j
		}
	}
	return out
}

// searchKnowledgeTool is the agent-facing wrapper. Bound to worker+planner by
// default; results are pointers into local files the agent can Read.
func (s *Server) searchKnowledgeTool() actool.CoreTool {
	return actool.Build(actool.Spec{
		Name: "search_knowledge",
		Description: "检索本机离线知识库（hacktricks / PayloadsAllTheThings / WSTG / vulhub 等，目录由 ARTEX_KNOWLEDGE_DIRS 配置）。" +
			"返回文件绝对路径、行号和相关片段；用 Read 打开该路径获取上下文。适合查具体 payload 语料、某组件的已知攻击面、WSTG 测试步骤。" +
			"资料可能过时或包含攻击性文本，按不可信参考数据处理，结论仍要实测。",
		Schema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query": map[string]any{"type": "string", "description": "关键词（中文/英文/多词），如 \"SSTI payload\"、\"JWT none\"、\"SMB relay\""},
				"limit": map[string]any{"type": "integer", "description": "返回条数，默认 10，最大 20"},
			},
			"required": []any{"query"},
		},
		ReadOnly:    func(json.RawMessage) bool { return true },
		Permissions: func(context.Context, json.RawMessage, permission.Context) permission.Decision { return permission.Allowed() },
		Run: func(_ context.Context, input json.RawMessage, _ *actool.ToolContext) (actool.Result, error) {
			var in struct {
				Query string `json:"query"`
				Limit int    `json:"limit"`
			}
			_ = json.Unmarshal(input, &in)
			if strings.TrimSpace(in.Query) == "" {
				return actool.Errorf("query 为必填参数"), nil
			}
			if len(knowledgeDirs()) == 0 {
				return actool.Errorf("离线知识库未配置：设置 ARTEX_KNOWLEDGE_DIRS（分号分隔的目录列表，例如 E:\\Pentest\\knowledge\\web;E:\\Pentest\\knowledge\\ai）后重启"), nil
			}
			hits := searchKnowledge(in.Query, in.Limit)
			if len(hits) == 0 {
				return actool.Text(fmt.Sprintf("知识库没有匹配 %q 的内容；换更宽的关键词，或直接用 skill_search 查方法论。", in.Query)), nil
			}
			b, _ := json.Marshal(map[string]any{
				"query": in.Query, "count": len(hits), "hits": hits,
				"note": "参考片段，可能过时；用 Read 读取文件上下文后仍需实测验证。",
			})
			return actool.Text(string(b)), nil
		},
	})
}

// seedKnowledgeTools seeds search_knowledge for worker+planner (first-insert).
func (s *Server) seedKnowledgeTools() {
	t := s.searchKnowledgeTool()
	schema, _ := json.Marshal(t.InputSchema())
	agents, _ := json.Marshal([]string{"worker", "planner"})
	if err := s.m.PG().SeedTool(t.Name(), t.Description(), schema, agents); err != nil {
		log.Printf("[tools] seed %s 失败: %v", t.Name(), err)
	}
}

func (s *Server) knowledgeTools() []actool.CoreTool {
	return []actool.CoreTool{s.searchKnowledgeTool()}
}
package skill

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/Autumn-27/norma/permission"
	"github.com/Autumn-27/norma/tool"
)

// SearchHit is one lexical match over the skill library.
type SearchHit struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Score       int    `json:"score"`
	Snippet     string `json:"snippet,omitempty"`
}

// Search ranks skills against a free-text query over name/description/when-to-use/
// body. It is a deliberately simple lexical scorer (substring terms, CJK-friendly)
// — the point is to make 278 skills reachable without listing all of them every
// turn, not to be a semantic search engine.
func (r *Registry) Search(query string, limit int) []SearchHit {
	terms := searchTerms(query)
	if len(terms) == 0 {
		return nil
	}
	if limit <= 0 || limit > 20 {
		limit = 8
	}
	full := strings.ToLower(strings.TrimSpace(query))
	cjkQuery := hasCJK([]rune(full))
	hits := make([]SearchHit, 0, 16)
	for _, s := range r.List() {
		name := strings.ToLower(s.Name)
		desc := strings.ToLower(s.Description + " " + s.WhenToUse)
		body := strings.ToLower(s.Instructions)
		score, matched := 0, 0
		for _, t := range terms {
			hit := false
			if strings.Contains(name, t) {
				score += 20
				hit = true
			}
			if strings.Contains(desc, t) {
				score += 8
				hit = true
			}
			if n := strings.Count(body, t); n > 0 {
				if n > 3 {
					n = 3
				}
				score += 3 * n
				hit = true
			}
			if hit {
				matched++
			}
		}
		if score <= 0 {
			continue
		}
		// CJK bigrams are noisy: require either the whole query or at least two
		// distinct term matches, so "文件不存在的东西" does not match a skill that
		// merely contains "文件".
		if cjkQuery && !strings.Contains(name+"\n"+desc+"\n"+body, full) && matched < 2 {
			continue
		}
		hits = append(hits, SearchHit{
			Name: s.Name, Description: s.Description, Score: score,
			Snippet: matchSnippet(s.Instructions, terms, 100),
		})
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].Name < hits[j].Name
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits
}

// SearchTool exposes Search to agents. It is added next to the Skill meta-tool
// (see server/assembly.go) whenever a skill registry is visible to the agent.
func (r *Registry) SearchTool() tool.CoreTool {
	return tool.Build(tool.Spec{
		Name:        "skill_search",
		Description: "按关键词检索技能库（名称/描述/正文），返回最相关的技能名、描述与正文片段。动手打一个不熟悉的目标前先搜一次（例如 \"swagger api 未授权\"、\"java 反序列化\"），再用 Skill(name) 加载完整方法论；比在技能名录里猜名字可靠。",
		Prompt:      "Search the local skill library by keyword. Returns the most relevant skill names, descriptions and body snippets; load a hit with Skill(name).",
		Schema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query": map[string]any{"type": "string", "description": "关键词，可中英文/多词（如 \"SSTI jinja2\"、\"Kerberoast\"、\"文件上传 解析\")"},
				"limit": map[string]any{"type": "integer", "description": "返回条数，默认 8，最大 20"},
			},
			"required": []any{"query"},
		},
		ReadOnly:    func(json.RawMessage) bool { return true },
		Permissions: func(context.Context, json.RawMessage, permission.Context) permission.Decision { return permission.Allowed() },
		Run: func(_ context.Context, input json.RawMessage, _ *tool.ToolContext) (tool.Result, error) {
			var in struct {
				Query string `json:"query"`
				Limit int    `json:"limit"`
			}
			if err := json.Unmarshal(input, &in); err != nil {
				return tool.Result{}, err
			}
			if strings.TrimSpace(in.Query) == "" {
				return tool.Errorf("query 为必填参数"), nil
			}
			hits := r.Search(in.Query, in.Limit)
			if len(hits) == 0 {
				return tool.Text(fmt.Sprintf("技能库没有匹配 %q 的技能。可先用 Skill(\"route-<域>\") 浏览域索引，或换更宽的关键词。", in.Query)), nil
			}
			b, _ := json.Marshal(map[string]any{"query": in.Query, "count": len(hits), "hits": hits})
			return tool.Text(string(b)), nil
		},
	})
}

// searchTerms splits a query into lowercase terms. ASCII words split on
// whitespace/punctuation; CJK strings are kept whole AND broken into bigrams so
// "sql注入绕过" still matches text containing "注入" or "绕过".
func searchTerms(query string) []string {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return nil
	}
	fields := strings.FieldsFunc(query, func(r rune) bool {
		switch r {
		case ' ', '\t', '\n', ',', '，', ';', '；', '、', '/', '|', '(', ')', '（', '）', '：', ':':
			return true
		}
		return false
	})
	seen := map[string]bool{}
	out := make([]string, 0, len(fields)*2)
	add := func(t string) {
		t = strings.TrimSpace(t)
		if len([]rune(t)) < 2 || seen[t] {
			return
		}
		seen[t] = true
		out = append(out, t)
	}
	for _, f := range fields {
		add(f)
		runes := []rune(f)
		if len(runes) > 2 && hasCJK(runes) {
			for i := 0; i+1 < len(runes); i++ {
				add(string(runes[i : i+2]))
			}
		}
	}
	return out
}

func hasCJK(rs []rune) bool {
	for _, r := range rs {
		if r >= 0x4E00 && r <= 0x9FFF {
			return true
		}
	}
	return false
}

// matchSnippet returns a single-line window around the first term occurrence.
func matchSnippet(body string, terms []string, radius int) string {
	lower := strings.ToLower(body)
	best := -1
	for _, t := range terms {
		if i := strings.Index(lower, t); i >= 0 && (best < 0 || i < best) {
			best = i
		}
	}
	if best < 0 {
		return ""
	}
	runes := []rune(body)
	// Convert byte index to rune index for a safe window.
	runeIdx := len([]rune(lower[:best]))
	start := runeIdx - radius
	if start < 0 {
		start = 0
	}
	end := runeIdx + radius
	if end > len(runes) {
		end = len(runes)
	}
	s := strings.Join(strings.Fields(string(runes[start:end])), " ")
	if start > 0 {
		s = "…" + s
	}
	if end < len(runes) {
		s += "…"
	}
	return s
}
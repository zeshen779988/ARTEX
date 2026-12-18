package skill

import (
	"context"
	"strings"
	"testing"

	"github.com/Autumn-27/norma/tool"
)

func TestSearchRanksNameOverBody(t *testing.T) {
	r := NewRegistry(
		Skill{Name: "ssrf-methodology", Description: "SSRF detection", Instructions: "test internal fetch"},
		Skill{Name: "misc", Description: "misc", Instructions: "mentions ssrf once in a long body about other things"},
	)
	hits := r.Search("ssrf", 5)
	if len(hits) != 2 {
		t.Fatalf("want 2 hits, got %+v", hits)
	}
	if hits[0].Name != "ssrf-methodology" {
		t.Fatalf("name match must outrank body mention: %+v", hits)
	}
	if hits[1].Snippet == "" {
		t.Fatalf("body-only hit should carry a snippet: %+v", hits)
	}
}

func TestSearchCJKSplitsIntoBigrams(t *testing.T) {
	r := NewRegistry(
		Skill{Name: "upload", Description: "文件上传绕过技巧", Instructions: "multipart 与解析"},
		Skill{Name: "unrelated", Description: "Kerberos 域渗透", Instructions: "dcsync"},
	)
	hits := r.Search("文件上传绕过", 5)
	if len(hits) == 0 || hits[0].Name != "upload" {
		t.Fatalf("CJK query missed: %+v", hits)
	}
	if len(r.Search("文件不存在的东西", 5)) != 0 {
		t.Fatal("non-matching query must return nothing")
	}
}

func TestSearchToolReturnsJSON(t *testing.T) {
	r := NewRegistry(Skill{Name: "ssti", Description: "template injection", Instructions: "{{7*7}}"})
	res, err := r.SearchTool().Call(context.Background(), []byte(`{"query":"ssti"}`), &tool.ToolContext{})
	if err != nil || res.IsError {
		t.Fatalf("search tool failed: %v %v", err, res.Flatten())
	}
	out := res.Flatten()
	if !strings.Contains(out, `"name":"ssti"`) || !strings.Contains(out, `"count":1`) {
		t.Fatalf("unexpected output: %s", out)
	}
	res, _ = r.SearchTool().Call(context.Background(), []byte(`{"query":"nonexistent-zzz"}`), &tool.ToolContext{})
	if res.IsError || !strings.Contains(res.Flatten(), "没有匹配") {
		t.Fatalf("empty search should explain, got %s", res.Flatten())
	}
}
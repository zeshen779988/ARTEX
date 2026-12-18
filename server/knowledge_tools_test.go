package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSearchKnowledgeScansCorpus(t *testing.T) {
	dir := t.TempDir()
	md := filepath.Join(dir, "ad.md")
	if err := os.WriteFile(md, []byte("# AD\n\nKerberoast: request service tickets and crack them offline.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ignore.bin"), []byte("Kerberoast but binary extension"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARTEX_KNOWLEDGE_DIRS", dir)

	hits := searchKnowledge("kerberoast", 5)
	if len(hits) != 1 || hits[0].Path != md {
		t.Fatalf("unexpected hits: %+v", hits)
	}
	if hits[0].Line != 3 {
		t.Fatalf("line number wrong: %+v", hits[0])
	}
	if !strings.Contains(hits[0].Snippet, "service tickets") {
		t.Fatalf("snippet missing match context: %q", hits[0].Snippet)
	}
}

func TestSearchKnowledgeNeedsConfig(t *testing.T) {
	t.Setenv("ARTEX_KNOWLEDGE_DIRS", "")
	if got := searchKnowledge("kerberoast", 5); got != nil {
		t.Fatalf("expected nil without configured dirs, got %+v", got)
	}
}

func TestKnowledgeTermsCJK(t *testing.T) {
	terms := knowledgeTerms("文件上传绕过")
	if len(terms) < 3 {
		t.Fatalf("expected whole term + bigrams, got %v", terms)
	}
}
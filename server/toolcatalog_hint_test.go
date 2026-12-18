package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildToolCatalogListsManagedDirs(t *testing.T) {
	dataDir := t.TempDir()
	toolsDir := filepath.Join(dataDir, "tools")
	if err := os.MkdirAll(toolsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"fscan.exe", "httpx", "katana"} {
		if err := os.WriteFile(filepath.Join(toolsDir, n), []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	extra := t.TempDir()
	for _, n := range []string{"nuclei.exe", "xray.exe"} {
		if err := os.WriteFile(filepath.Join(extra, n), []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("ARTEX_EXTRA_PATH", extra)

	cat := buildToolCatalog(dataDir)
	for _, want := range []string{toolsDir, extra, "fscan", "httpx", "katana", "nuclei", "xray"} {
		if !strings.Contains(cat, want) {
			t.Fatalf("catalog missing %q:\n%s", want, cat)
		}
	}
	if strings.Contains(cat, ".exe") {
		t.Fatalf(".exe suffix should be stripped for readability:\n%s", cat)
	}
}

func TestBuildToolCatalogEmpty(t *testing.T) {
	t.Setenv("ARTEX_EXTRA_PATH", "")
	if cat := buildToolCatalog(t.TempDir()); cat != "" {
		t.Fatalf("expected empty catalog, got %q", cat)
	}
}
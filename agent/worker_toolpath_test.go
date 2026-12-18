package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestToolsPathEnvPrependsManagedDirs(t *testing.T) {
	dataDir := t.TempDir()
	toolsDir := filepath.Join(dataDir, "tools")
	if err := os.MkdirAll(toolsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	extra := t.TempDir()
	t.Setenv("ARTEX_EXTRA_PATH", extra)

	env := toolsPathEnv([]string{"FOO=1"}, dataDir)
	joined := strings.Join(env, "\n")
	pathLine := ""
	for _, e := range env {
		if strings.HasPrefix(e, "PATH=") {
			pathLine = e
		}
	}
	if pathLine == "" {
		t.Fatalf("PATH not injected: %v", env)
	}
	parts := filepath.SplitList(strings.TrimPrefix(pathLine, "PATH="))
	if len(parts) < 2 || parts[0] != toolsDir || parts[1] != extra {
		t.Fatalf("managed dirs must lead PATH: %v", parts)
	}
	if !strings.Contains(joined, "ARTEX_TOOLS_DIR="+toolsDir) {
		t.Fatalf("ARTEX_TOOLS_DIR missing: %v", env)
	}
}

func TestToolsPathEnvNoDirsLeavesEnv(t *testing.T) {
	t.Setenv("ARTEX_EXTRA_PATH", "")
	env := toolsPathEnv(nil, t.TempDir()) // data/tools does not exist there
	if len(env) != 0 {
		t.Fatalf("expected unchanged env, got %v", env)
	}
}
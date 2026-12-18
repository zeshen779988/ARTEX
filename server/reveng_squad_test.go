package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Autumn-27/artex/db"
)

func TestSplitArgs(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{`claude -p {prompt}`, []string{"claude", "-p", "{prompt}"}},
		{`"C:\Program Files\nodejs\node.exe" "C:\a b\index.js" -p {prompt}`,
			[]string{`C:\Program Files\nodejs\node.exe`, `C:\a b\index.js`, "-p", "{prompt}"}},
		{`'quoted arg' plain`, []string{"quoted arg", "plain"}},
		{`  spaced   out  `, []string{"spaced", "out"}},
	}
	for _, c := range cases {
		got, err := splitArgs(c.in)
		if err != nil {
			t.Fatalf("splitArgs(%q): %v", c.in, err)
		}
		if len(got) != len(c.want) {
			t.Fatalf("splitArgs(%q) = %v, want %v", c.in, got, c.want)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("splitArgs(%q)[%d] = %q, want %q", c.in, i, got[i], c.want[i])
			}
		}
	}
	if _, err := splitArgs(`"unclosed`); err == nil {
		t.Fatal("unclosed quote should error")
	}
}

func TestCleanCLIOutput(t *testing.T) {
	in := "\x1b[32mgreen\x1b[0m line1\r\nline2\rdone"
	got := cleanCLIOutput(in)
	want := "green line1\nline2\ndone"
	if got != want {
		t.Fatalf("cleanCLIOutput = %q, want %q", got, want)
	}
}

func TestClipForDB(t *testing.T) {
	long := strings.Repeat("逆", 1000)
	got := clipForDB(long, 100)
	if !strings.HasSuffix(got, "…(已截断)") {
		t.Fatalf("clipForDB should mark truncation: %q", got[len(got)-20:])
	}
	if short := clipForDB("ok", 100); short != "ok" {
		t.Fatalf("clipForDB short = %q", short)
	}
}

func TestBuildSquadRoster(t *testing.T) {
	orch := &db.RevEngAgent{Key: "claude-code", Name: "Claude Code"}
	targets := []*db.RevEngAgent{orch, {Key: "workbuddy", Name: "WorkBuddy"}}
	got := buildSquadRoster(targets, orch)
	if got != "Claude Code(主指挥·你)、WorkBuddy" {
		t.Fatalf("buildSquadRoster = %q", got)
	}
}

func TestRelayPromptsCarryTeamContext(t *testing.T) {
	orch := &db.RevEngAgent{Key: "claude-code", Name: "Claude Code"}
	worker := &db.RevEngAgent{Key: "workbuddy", Name: "WorkBuddy"}
	file := &db.ReverseSession{FileName: "sample.exe", FileSize: 4096, SHA256: "abc", FileType: "PE32", FilePath: `E:\x\sample.exe`}
	prev := []squadMemberResult{
		{Name: "WorkBuddy", Out: "发现 UPX 节区", Failed: false},
		{Name: "Codex", Out: "认证失败", Failed: true},
	}

	plan := buildPlanPrompt(orch, "分析这个样本", file, buildSquadRoster([]*db.RevEngAgent{orch, worker}, orch), "")
	if !strings.Contains(plan, "主指挥") || !strings.Contains(plan, "分析这个样本") ||
		!strings.Contains(plan, "sample.exe") {
		t.Fatalf("plan prompt missing context:\n%s", plan)
	}

	work := buildWorkPrompt(worker, "分析这个样本", file, orch.Name, "先看节区", prev, "")
	for _, want := range []string{"先看节区", "发现 UPX 节区", "认证失败", "样本"} {
		if !strings.Contains(work, want) {
			t.Fatalf("work prompt missing %q:\n%s", want, work)
		}
	}

	decision := buildDecisionPrompt(orch, "分析这个样本", file, "先看节区", prev, "")
	for _, want := range []string{"最终决策", "发现 UPX 节区", "认证失败"} {
		if !strings.Contains(decision, want) {
			t.Fatalf("decision prompt missing %q:\n%s", want, decision)
		}
	}
}

func TestSquadSkillsBlock(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"wj-reverse", "tm", ".hidden"} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name, "SKILL.md"), []byte("# x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// 没有 SKILL.md 的目录不算技能
	if err := os.MkdirAll(filepath.Join(dir, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := &Server{skillDir: dir}
	block := s.squadSkillsBlock()
	if !strings.Contains(block, dir) || !strings.Contains(block, "wj-reverse") {
		t.Fatalf("skills block missing root/name:\n%s", block)
	}
	if strings.Contains(block, ".hidden") || strings.Contains(block, "empty") {
		t.Fatalf("skills block should skip hidden/malformed dirs:\n%s", block)
	}
	if empty := (&Server{}).squadSkillsBlock(); empty != "" {
		t.Fatalf("empty skillDir should yield empty block, got %q", empty)
	}
}
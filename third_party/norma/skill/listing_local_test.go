package skill

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// TestLocalListingBudget is a local-only probe: it loads the real ARTEX skill
// directory and reports how many skills keep their description in the
// Skill meta-tool prompt after the maxSkillListingChars patch.
func TestLocalListingBudget(t *testing.T) {
	const dir = `E:\Pentest\tools\artex-ymh\skills`
	r, err := LoadDir(dir)
	if err != nil {
		t.Fatalf("LoadDir: %v", err)
	}
	l := r.listing()
	described, nameOnly := 0, 0
	for _, line := range strings.Split(l, "\n") {
		if !strings.HasPrefix(line, "- ") {
			continue
		}
		if strings.Contains(line, ": ") {
			described++
		} else {
			nameOnly++
		}
	}
	t.Logf("skills=%d listing_chars=%d described=%d name_only=%d", len(r.List()), len(l), described, nameOnly)
	if head := strings.TrimSpace(l); !strings.HasPrefix(head, "【先查路由】") {
		t.Errorf("route hint missing at listing head, got: %.80s", head)
	} else {
		t.Logf("head=%.120s", head)
	}
	if nameOnly > 0 {
		t.Errorf("still %d skills without description", nameOnly)
	}
	if !utf8.ValidString(l) {
		t.Error("listing is not valid UTF-8 - a description was byte-sliced mid-character")
	}
	if strings.Contains(l, "\uFFFD") {
		t.Error("listing contains U+FFFD replacement chars")
	}
}

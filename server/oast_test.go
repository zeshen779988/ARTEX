package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/oast"
)

func testOASTServer(t *testing.T) (*Server, []string) {
	t.Helper()
	s := &Server{oast: oast.New()}
	s.oast.SetBase("http://artex.test")
	tools := s.oastTools()
	names := make([]string, 0, len(tools))
	for _, tl := range tools {
		names = append(names, tl.Name())
	}
	return s, names
}

func oastToolByName(s *Server, name string) func(ctx context.Context, raw json.RawMessage) (string, bool) {
	for _, tl := range s.oastTools() {
		if tl.Name() != name {
			continue
		}
		return func(ctx context.Context, raw json.RawMessage) (string, bool) {
			r, err := tl.Call(ctx, raw, nil)
			if err != nil {
				return err.Error(), true
			}
			return r.Flatten(), r.IsError
		}
	}
	return nil
}

func TestOASTToolsMintPollAndIsolation(t *testing.T) {
	s, names := testOASTServer(t)
	if len(names) != 2 || names[0] != "oast_mint" || names[1] != "oast_poll" {
		t.Fatalf("unexpected tools: %v", names)
	}
	ctx := agent.WithRunInfo(context.Background(), agent.RunInfo{TaskID: 7, IntentID: 3})
	mint := oastToolByName(s, "oast_mint")
	poll := oastToolByName(s, "oast_poll")

	out, isErr := mint(ctx, json.RawMessage(`{"kind":"ssrf","note":"img url"}`))
	if isErr || !strings.Contains(out, "http://artex.test/o/") {
		t.Fatalf("mint failed: %s", out)
	}
	var minted struct {
		Token string `json:"token"`
		URL   string `json:"url"`
	}
	if err := json.Unmarshal([]byte(out), &minted); err != nil || minted.Token == "" {
		t.Fatalf("mint output not JSON: %s (%v)", out, err)
	}

	// No hits yet.
	if out, _ := poll(ctx, json.RawMessage(`{}`)); !strings.Contains(out, "暂无") {
		t.Fatalf("poll before hit: %s", out)
	}

	// Simulate the target dialing back.
	req := httptest.NewRequest("GET", "/o/"+minted.Token+"?x=1", nil)
	req.RemoteAddr = "203.0.113.5:6666"
	if _, ok := s.oast.Record(req); !ok {
		t.Fatal("hit was not attributed")
	}
	out, _ = poll(ctx, json.RawMessage(`{"token":"`+minted.Token+`"}`))
	if !strings.Contains(out, "203.0.113.5") || !strings.Contains(out, "ssrf") {
		t.Fatalf("poll after hit: %s", out)
	}

	// Another task must not see this task's hits or tokens.
	other := agent.WithRunInfo(context.Background(), agent.RunInfo{TaskID: 8})
	if out, isErr := poll(other, json.RawMessage(`{}`)); isErr || !strings.Contains(out, "暂无") {
		t.Fatalf("cross-task poll leaked: %s", out)
	}
	if _, isErr := poll(other, json.RawMessage(`{"token":"`+minted.Token+`"}`)); !isErr {
		t.Fatal("cross-task token poll must be rejected")
	}

	// Chat runs (no task) cannot mint.
	if _, isErr := mint(context.Background(), json.RawMessage(`{}`)); !isErr {
		t.Fatal("mint outside a task must be rejected")
	}
}

func TestOASTGateExemption(t *testing.T) {
	// The OAST callback surface must bypass the decoy gate like /s/ does.
	g := &Gate{}
	called := false
	h := g.wrap(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/o/abc", nil))
	if !called {
		t.Fatal("/o/ must bypass the gate (targets have no gate cookie)")
	}
}
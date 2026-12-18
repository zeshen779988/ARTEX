package oast

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMintRequiresBase(t *testing.T) {
	c := New()
	if _, _, err := c.Mint(1, 2, "ssrf", ""); err == nil || !strings.Contains(err.Error(), "ARTEX_OAST_PUBLIC") {
		t.Fatalf("mint without base must explain configuration, got %v", err)
	}
	c.SetBase("http://203.0.113.10:8787/")
	token, url, err := c.Mint(1, 2, "ssrf", "login form")
	if err != nil {
		t.Fatal(err)
	}
	if len(token) != 24 || !isHex(token) {
		t.Fatalf("bad token %q", token)
	}
	if url != "http://203.0.113.10:8787/o/"+token {
		t.Fatalf("bad url %q", url)
	}
}

func TestRecordAndPoll(t *testing.T) {
	c := New()
	c.SetBase("http://artex.test")
	token, _, err := c.Mint(7, 3, "rce", "curl canary")
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/o/"+token+"/anything?q=1", strings.NewReader("pong"))
	req.RemoteAddr = "198.51.100.9:4444"
	req.Header.Set("User-Agent", "curl/8.0")

	hit, ok := c.Record(req)
	if !ok {
		t.Fatal("minted token must be recorded")
	}
	if hit.TaskID != 7 || hit.IntentID != 3 || hit.Kind != "rce" || hit.RemoteAddr != "198.51.100.9" {
		t.Fatalf("hit mangled: %+v", hit)
	}
	if !hit.First {
		t.Fatal("first hit must be flagged")
	}
	if hit.Body != "pong" || hit.UserAgent != "curl/8.0" || hit.Query != "q=1" {
		t.Fatalf("hit details lost: %+v", hit)
	}

	req2 := httptest.NewRequest("POST", "/o/"+token, nil)
	req2.RemoteAddr = "198.51.100.9:4445"
	if h2, ok := c.Record(req2); !ok || h2.First {
		t.Fatalf("second hit must be recorded without First, got %+v ok=%v", h2, ok)
	}

	hits := c.Poll(7, "", time.Time{}, 10)
	if len(hits) != 2 {
		t.Fatalf("want 2 hits, got %d", len(hits))
	}
	if got := c.Poll(7, token, time.Time{}, 10); len(got) != 2 {
		t.Fatalf("token filter lost hits: %d", len(got))
	}
	if got := c.Poll(8, "", time.Time{}, 10); len(got) != 0 {
		t.Fatalf("other task must not see hits: %d", len(got))
	}
	if _, n, ok := c.TokenInfo(token); !ok || n != 2 {
		t.Fatalf("token info: ok=%v n=%d", ok, n)
	}
}

func TestUnknownTokenIsNotFound(t *testing.T) {
	c := New()
	c.SetBase("http://artex.test")
	req := httptest.NewRequest("GET", "/o/0123456789abcdef01234567", nil)
	if _, ok := c.Record(req); ok {
		t.Fatal("unknown token must not record")
	}
	if _, _, ok := c.TokenInfo("0123456789abcdef01234567"); ok {
		t.Fatal("unknown token must not resolve")
	}
}
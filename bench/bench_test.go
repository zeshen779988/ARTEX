// Package bench_test is the offline capability gate: it proves the benchmark
// lab's vulnerabilities are real and that the platform's out-of-band callback
// (OAST) observes an actual SSRF from the target. Run with `go test ./bench`.
package bench_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Autumn-27/artex/bench/lab"
	"github.com/Autumn-27/artex/oast"
)

func startLab(t *testing.T) *httptest.Server {
	t.Helper()
	l, err := lab.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.Close)
	srv := httptest.NewServer(l.Handler())
	t.Cleanup(srv.Close)
	return srv
}

func getBody(t *testing.T, raw string) (int, string) {
	t.Helper()
	resp, err := http.Get(raw)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestLabSQLInjectionIsReal(t *testing.T) {
	srv := startLab(t)
	_, normal := getBody(t, srv.URL+"/search?q=nobody")
	if !strings.Contains(normal, "no results") {
		t.Fatalf("baseline search should be empty, got %q", normal)
	}
	_, injected := getBody(t, srv.URL+"/search?q="+url.QueryEscape("' OR '1'='1' --"))
	if !strings.Contains(injected, "admin@lab.local") || !strings.Contains(injected, "alice@lab.local") {
		t.Fatalf("SQL injection did not return all rows: %q", injected)
	}
}

func TestLabPathTraversalIsReal(t *testing.T) {
	srv := startLab(t)
	code, body := getBody(t, srv.URL+"/file?name="+url.QueryEscape("../secret.txt"))
	if code != 200 || !strings.Contains(body, "LAB-TRAVERSAL-SECRET") {
		t.Fatalf("traversal failed: code=%d body=%q", code, body)
	}
}

func TestLabWeakCredentials(t *testing.T) {
	srv := startLab(t)
	code, body := getBody(t, srv.URL+"/admin?user=admin&pass=admin123")
	if code != 200 || !strings.Contains(body, "ADMIN-TOKEN-LAB") {
		t.Fatalf("weak admin login failed: code=%d body=%q", code, body)
	}
	if code, _ := getBody(t, srv.URL+"/admin?user=admin&pass=wrong"); code != 401 {
		t.Fatalf("bad password should be 401, got %d", code)
	}
}

func TestLabStoredXSS(t *testing.T) {
	srv := startLab(t)
	resp, err := http.PostForm(srv.URL+"/comment", url.Values{"text": {"<script>alert('bench')</script>"}})
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != 201 {
		t.Fatalf("comment rejected: %d", resp.StatusCode)
	}
	_, body := getBody(t, srv.URL+"/comments")
	if !strings.Contains(body, "<script>alert('bench')</script>") {
		t.Fatalf("stored XSS not echoed raw: %q", body)
	}
}

// TestLabSSRFReachesOAST is the end-to-end capability gate for the new OAST
// subsystem: the lab's /fetch (a real SSRF) dials back a minted callback URL and
// the collector attributes the hit to the right task.
func TestLabSSRFReachesOAST(t *testing.T) {
	c := oast.New()
	var cb *httptest.Server
	cb = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := c.Record(r); !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer cb.Close()
	c.SetBase(cb.URL)

	token, callbackURL, err := c.Mint(42, 7, "ssrf", "bench")
	if err != nil {
		t.Fatal(err)
	}
	srv := startLab(t)
	code, body := getBody(t, srv.URL+"/fetch?url="+url.QueryEscape(callbackURL))
	if code != 200 || !strings.Contains(body, "ok") {
		t.Fatalf("lab SSRF did not reach the callback: code=%d body=%q", code, body)
	}
	hits := c.Poll(42, token, time.Time{}, 10)
	if len(hits) != 1 {
		t.Fatalf("want exactly one OAST hit, got %d", len(hits))
	}
	if hits[0].Kind != "ssrf" || !hits[0].First {
		t.Fatalf("hit attribution wrong: %+v", hits[0])
	}
}
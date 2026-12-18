package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestIsForbiddenAgentHost(t *testing.T) {
	for _, h := range []string{"www.gov.cn", "GOV.CN", "sub.mil.cn", "x.gov.hk", "x.gov.mo", "x.gov.tw", "x.gov.", "  a.gov.cn  "} {
		if !isForbiddenAgentHost(h) {
			t.Errorf("%q must be forbidden", h)
		}
	}
	for _, h := range []string{"example.com", "gov.cn.evil.com", "notgov.cn", "gov.example.com"} {
		if isForbiddenAgentHost(h) {
			t.Errorf("%q must be allowed", h)
		}
	}
}

func TestCheckHTTPTargetBoundary(t *testing.T) {
	ts := &ToolSet{}
	if err := ts.checkHTTPTarget("https://www.gov.cn/a"); err == nil || !strings.Contains(err.Error(), "禁区") {
		t.Fatalf("gov target must be rejected, got %v", err)
	}
	if err := ts.checkHTTPTarget("ftp://example.com/x"); err == nil {
		t.Fatal("non-http scheme must be rejected")
	}
	if err := ts.checkHTTPTarget("http://[::1"); err == nil {
		t.Fatal("malformed URL must be rejected")
	}
	// No asset store / no task → scope is unknown, which stays fail-open.
	if err := ts.checkHTTPTarget("https://example.com/x"); err != nil {
		t.Fatalf("plain target must pass without scope, got %v", err)
	}
}

func TestDoProbeReadsResponseAndTitle(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Test", "yes")
		_, _ = w.Write([]byte(`<html><head><title>Hello   World</title></head><body>ok</body></html>`))
	}))
	defer srv.Close()

	ts := &ToolSet{}
	res, err := ts.doProbe(context.Background(), srv.URL, "GET", nil, "", "", 5, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != 200 || !strings.Contains(res.Body, "ok") {
		t.Fatalf("unexpected probe result: %+v", res)
	}
	if res.Title != "Hello World" {
		t.Fatalf("title extraction: got %q", res.Title)
	}
	if len(res.BodyHash) != 16 {
		t.Fatalf("body hash should be 16 hex chars, got %q", res.BodyHash)
	}
	if res.Headers["X-Test"] != "yes" {
		t.Fatalf("headers not captured: %v", res.Headers)
	}
}

func TestDoProbeBinaryBodyAndRedirect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/final", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte{0xff, 0xfe, 0x00, 0x01})
	}))
	defer srv.Close()

	ts := &ToolSet{}
	res, err := ts.doProbe(context.Background(), srv.URL+"/bin", "GET", nil, "", "", 5, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(res.Body, "[二进制响应") {
		t.Fatalf("binary body must be hex-previewed, got %q", res.Body)
	}

	red, err := ts.doProbe(context.Background(), srv.URL+"/redirect", "GET", nil, "", "", 5, false)
	if err != nil {
		t.Fatal(err)
	}
	if red.Status != http.StatusFound {
		t.Fatalf("follow_redirects=false must surface the 302, got %d", red.Status)
	}
}

func TestDiffVerdict(t *testing.T) {
	a := &httpProbeResult{Status: 200, BodyLen: 10, BodyHash: "aaaa"}
	b := &httpProbeResult{Status: 200, BodyLen: 10, BodyHash: "aaaa"}
	if v := diffVerdict(a, b, 1.0, "", false, false); !strings.Contains(v, "同质") {
		t.Fatalf("identical responses must warn about fake 200, got %q", v)
	}
	c := &httpProbeResult{Status: 500, BodyLen: 99, BodyHash: "bbbb"}
	if v := diffVerdict(a, c, 0.4, "", false, false); !strings.Contains(v, "可观察差异") {
		t.Fatalf("status/similarity change must be a positive hint, got %q", v)
	}
	d := &httpProbeResult{Status: 200, BodyLen: 12, BodyHash: "cccc"}
	if v := diffVerdict(a, d, 0.95, "CANARY", false, true); !strings.Contains(v, "强阳性") {
		t.Fatalf("marker-only in attack must be strong positive, got %q", v)
	}
	if v := diffVerdict(a, d, 0.95, "CANARY", true, true); strings.Contains(v, "强阳性") {
		t.Fatalf("marker in both must not be treated as positive, got %q", v)
	}
}

func TestStripHTMLTags(t *testing.T) {
	if got := stripHTMLTags("<b>a</b> &amp; <i>b</i>"); got != "a &amp; b" {
		t.Fatalf("got %q", got)
	}
}
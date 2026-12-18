package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHostAllowed(t *testing.T) {
	t.Setenv("ARTEX_ALLOWED_HOSTS", "artex.lan, console.internal")
	yes := []string{
		"127.0.0.1:8787", "192.168.110.175:8787", "localhost:8787", "[::1]:8787",
		"example.com", "foo.test", "x.localhost", "artex.lan:8787", "sub.artex.lan",
	}
	for _, h := range yes {
		if !hostAllowed(h) {
			t.Errorf("hostAllowed(%q) = false, want true", h)
		}
	}
	no := []string{"", "evil.com", "attacker.example.org", "artex.lan.evil.com", "rebind.io:8787"}
	for _, h := range no {
		if hostAllowed(h) {
			t.Errorf("hostAllowed(%q) = true, want false", h)
		}
	}
}

func TestHostGuardBlocksForeignHost(t *testing.T) {
	h := hostGuard(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "http://evil.com/api/tasks", nil)
	req.Host = "evil.com"
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("foreign host status=%d, want 403", rec.Code)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "http://127.0.0.1:8787/api/tasks", nil)
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "ok" {
		t.Fatalf("loopback host status=%d body=%q", rec.Code, rec.Body.String())
	}
}

func TestCORSOnlyForAllowedOrigins(t *testing.T) {	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	h := cors(ok)

	// Allowed origin is echoed back (no wildcard).
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "http://127.0.0.1:8787/api/health", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	h.ServeHTTP(rec, req)
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:3000" {
		t.Fatalf("ACAO=%q, want echoed origin", got)
	}

	// Foreign origin is rejected outright.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "http://127.0.0.1:8787/api/health", nil)
	req.Header.Set("Origin", "https://evil.com")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("foreign origin status=%d, want 403", rec.Code)
	}

	// No Origin (same-origin fetch / CLI): no CORS headers, request passes.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest("GET", "http://127.0.0.1:8787/api/health", nil)
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("no-origin request status=%d acao=%q", rec.Code, rec.Header().Get("Access-Control-Allow-Origin"))
	}
}

func TestLANReadOnlyMode(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	do := func(h http.Handler, method, remote string) int {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, "http://127.0.0.1:8787/api/tasks", nil)
		req.RemoteAddr = remote
		h.ServeHTTP(rec, req)
		return rec.Code
	}

	// Off by default: LAN writes pass.
	if code := do(lanReadOnly(ok), "POST", "192.168.110.20:5555"); code != http.StatusOK {
		t.Fatalf("default off: LAN POST status=%d, want 200", code)
	}

	t.Setenv("ARTEX_LAN_READONLY", "1")
	h := lanReadOnly(ok)
	if code := do(h, "POST", "192.168.110.20:5555"); code != http.StatusForbidden {
		t.Fatalf("LAN POST status=%d, want 403", code)
	}
	if code := do(h, "GET", "192.168.110.20:5555"); code != http.StatusOK {
		t.Fatalf("LAN GET status=%d, want 200", code)
	}
	if code := do(h, "POST", "127.0.0.1:5555"); code != http.StatusOK {
		t.Fatalf("loopback POST status=%d, want 200", code)
	}
	if code := do(h, "POST", "[::1]:5555"); code != http.StatusOK {
		t.Fatalf("loopback v6 POST status=%d, want 200", code)
	}
}
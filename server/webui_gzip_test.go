//go:build embedui

package server

import (
	"io/fs"
	"net/http/httptest"
	"strings"
	"testing"
)

// findLargeAsset returns the path (relative to the dist root) of the first
// compressible asset above min bytes — chunk names are content-hashed, so tests
// must discover one instead of hardcoding.
func findLargeAsset(t *testing.T, min int64) string {
	t.Helper()
	root := webuiRoot()
	var found string
	_ = fs.WalkDir(root, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || found != "" || !compressibleAsset(p) {
			return nil
		}
		info, ierr := d.Info()
		if ierr == nil && info.Size() >= min {
			found = p
		}
		return nil
	})
	if found == "" {
		t.Fatalf("no compressible asset >= %d bytes in embedded dist", min)
	}
	return found
}

func TestWebuiServesGzipWhenAccepted(t *testing.T) {
	s := &Server{}
	h := s.webuiHandler()
	asset := findLargeAsset(t, 50000)

	req := httptest.NewRequest("GET", "/"+asset, nil)
	req.Header.Set("Accept-Encoding", "gzip, deflate, br")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("status=%d", rec.Code)
	}
	if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding=%q, want gzip", got)
	}
	if !strings.Contains(rec.Header().Get("Vary"), "Accept-Encoding") {
		t.Fatalf("Vary=%q", rec.Header().Get("Vary"))
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "javascript") && !strings.Contains(ct, "css") {
		t.Fatalf("Content-Type=%q", ct)
	}
	gzLen := rec.Body.Len()
	if cl := rec.Header().Get("Content-Length"); cl == "" || cl != itoa(gzLen) {
		t.Fatalf("Content-Length=%q body=%d", cl, gzLen)
	}

	// Same asset without Accept-Encoding: raw bytes, no Content-Encoding.
	req = httptest.NewRequest("GET", "/"+asset, nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Header().Get("Content-Encoding") != "" {
		t.Fatalf("plain: status=%d encoding=%q", rec.Code, rec.Header().Get("Content-Encoding"))
	}
	if rec.Body.Len() <= gzLen {
		t.Fatalf("raw body (%d) should exceed gzip body (%d)", rec.Body.Len(), gzLen)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
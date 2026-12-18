package traffic

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// freeAddr returns a loopback address that was just free (best effort — the
// listener is closed so the proxy can bind it).
func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

func waitDial(t *testing.T, addr string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		c, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err == nil {
			_ = c.Close()
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("proxy %s did not start listening", addr)
}

func TestReplayRecordedExchange(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprintf(w, "value=%s", r.URL.Query().Get("x"))
	}))
	defer target.Close()

	dir := t.TempDir()
	addr := freeAddr(t)
	tr, err := Open(dir, addr)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = tr.Start() }()
	defer tr.Close()
	waitDial(t, addr)

	proxyU, err := url.Parse(tr.ProxyAddr())
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyU)}, Timeout: 10 * time.Second}
	resp, err := client.Get(target.URL + "/a?x=1")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()

	var meta []ExchangeMeta
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		meta, _ = tr.Search("127.0.0.1", 0, 10)
		if len(meta) > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(meta) == 0 {
		t.Fatal("exchange was not recorded")
	}
	id := meta[0].ID

	// Unmodified replay must match the recorded response.
	out, err := tr.Replay(context.Background(), ReplayReq{ID: id})
	if err != nil {
		t.Fatal(err)
	}
	diff := out["diff"].(map[string]any)
	if diff["status_equal"] != true || diff["body_equal"] != true {
		t.Fatalf("unmodified replay should be identical, diff=%v", diff)
	}

	// Edited replay (query changed) must show an observable difference.
	edited := target.URL + "/a?x=2"
	out, err = tr.Replay(context.Background(), ReplayReq{ID: id, URL: edited})
	if err != nil {
		t.Fatal(err)
	}
	diff = out["diff"].(map[string]any)
	if diff["body_equal"] == true {
		t.Fatalf("edited replay must differ from the original, diff=%v", diff)
	}
	preview := out["response"].(map[string]any)["body_preview"].(string)
	if !strings.Contains(preview, "value=2") {
		t.Fatalf("replay did not hit the edited URL, preview=%q", preview)
	}

	// The replay itself must be recorded as new traffic.
	var after []ExchangeMeta
	for time.Now().Before(deadline) {
		after, _ = tr.Search("127.0.0.1", 0, 10)
		if len(after) >= 3 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(after) < 3 {
		t.Fatalf("replays were not recorded, have %d exchanges", len(after))
	}

	// Operator boundary: a replay retargeted at a government host is refused.
	if _, err := tr.Replay(context.Background(), ReplayReq{ID: id, URL: "http://www.gov.cn/"}); err == nil || !strings.Contains(err.Error(), "禁区") {
		t.Fatalf("gov replay must be refused, got %v", err)
	}
}

func TestReplayRejectsUnknownID(t *testing.T) {
	dir := t.TempDir()
	tr, err := Open(dir, "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	if _, err := tr.Replay(context.Background(), ReplayReq{ID: "nope"}); err == nil {
		t.Fatal("unknown exchange must error")
	}
}

func TestParseRawHeadersAndSplit(t *testing.T) {
	head, body := splitRawHTTP("POST /x HTTP/1.1\r\nHost: a.test\r\nX-A: 1\r\nX-A: 2\r\nContent-Length: 3\r\n\r\nabc")
	if string(body) != "abc" {
		t.Fatalf("body=%q", body)
	}
	h := parseRawHeaders(head)
	if h["Host"] != "a.test" || h["X-A"] != "1, 2" {
		t.Fatalf("headers=%v", h)
	}
}
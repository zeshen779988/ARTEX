package server

import (
	"strings"
	"testing"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/traffic"
)

func TestSurfaceCanonicalURL(t *testing.T) {
	cases := []struct {
		name string
		ev   traffic.RecordEvent
		want string
	}{
		{
			name: "query values collapse to template",
			ev:   traffic.RecordEvent{URL: "https://a.test:8443/api/user?id=1&x=2", URLTemplate: "/api/user"},
			want: "https://a.test:8443/api/user",
		},
		{
			name: "empty template falls back to path template",
			ev:   traffic.RecordEvent{URL: "http://a.test/api/user/12345"},
			want: "http://a.test/api/user/{id}",
		},
		{
			name: "empty path becomes root",
			ev:   traffic.RecordEvent{URL: "http://a.test", URLTemplate: ""},
			want: "http://a.test/",
		},
		{
			name: "invalid URL passes through",
			ev:   traffic.RecordEvent{URL: "not a url"},
			want: "not a url",
		},
	}
	for _, c := range cases {
		if got := canonicalSurfaceURL(c.ev); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}

func TestSurfaceKeySeparatesEndpoints(t *testing.T) {
	a := traffic.RecordEvent{Method: "GET", Host: "A.test", URL: "http://a.test/api/a", URLTemplate: "/api/a"}
	b := traffic.RecordEvent{Method: "GET", Host: "a.test", URL: "http://a.test/api/b", URLTemplate: "/api/b"}
	ka := surfaceKey(7, a, nil)
	kb := surfaceKey(7, b, nil)
	if ka == kb {
		t.Fatalf("different endpoints must not share a key: %q", ka)
	}
	if !strings.HasPrefix(ka, "7|GET|a.test|/api/a") {
		t.Fatalf("unexpected key shape: %q", ka)
	}
}

func TestExtractSurfaceParams(t *testing.T) {
	ev := traffic.RecordEvent{
		URL:         "https://a.test/x?q=1&q=2&debug=1",
		ContentType: "application/json; charset=utf-8",
		RequestBody: []byte(`{"user":"admin","pass":"x"}`),
		Cookie:      "sid=abc; theme=dark; sid=dup",
	}
	params := extractSurfaceParams(ev)
	got := map[string]bool{}
	for _, p := range params {
		got[p["location"].(string)+":"+p["name"].(string)] = true
	}
	for _, want := range []string{"query:q", "query:debug", "body:user", "body:pass", "cookie:sid", "cookie:theme"} {
		if !got[want] {
			t.Errorf("missing param %s in %v", want, params)
		}
	}
	if got["cookie:sid"] != true || len(params) != 6 {
		t.Errorf("duplicate/dedup mismatch: %v", params)
	}

	form := extractSurfaceParams(traffic.RecordEvent{
		URL:         "http://a.test/login",
		ContentType: "application/x-www-form-urlencoded",
		RequestBody: []byte("username=u&password=p"),
	})
	names := map[string]bool{}
	for _, p := range form {
		names[p["location"].(string)+":"+p["name"].(string)] = true
	}
	if !names["body:username"] || !names["body:password"] {
		t.Fatalf("form body params not extracted: %v", form)
	}
}

func TestIsForbiddenSurfaceHost(t *testing.T) {
	for _, h := range []string{"www.gov.cn", "GOV.CN", "sub.mil.cn", "x.gov.hk", "x.gov.mo", "x.gov.tw", "x.gov.", "  a.gov.cn  "} {
		if !isForbiddenSurfaceHost(h) {
			t.Errorf("%q must be forbidden", h)
		}
	}
	for _, h := range []string{"example.com", "gov.cn.evil.com", "notgov.cn", "gov.example.com", ""} {
		if isForbiddenSurfaceHost(h) {
			t.Errorf("%q must be allowed", h)
		}
	}
}

func TestSurfaceRecordFiltersBeforeQueue(t *testing.T) {
	si := &surfaceIngest{
		as:     &db.AssetStore{},
		ch:     make(chan surfaceEvent, 8),
		seen:   map[string]struct{}{},
		scoped: map[string]struct{}{},
	}
	// Global recorder (taskID 0) and gov hosts must never queue.
	si.Record(0, traffic.RecordEvent{Host: "a.test", Method: "GET", URL: "http://a.test/"})
	si.Record(7, traffic.RecordEvent{Host: "www.gov.cn", Method: "GET", URL: "http://www.gov.cn/"})
	si.Record(7, traffic.RecordEvent{Host: "", Method: "GET", URL: "http://a.test/"})
	if len(si.ch) != 0 {
		t.Fatalf("filtered events reached the queue: %d", len(si.ch))
	}
	si.Record(7, traffic.RecordEvent{Host: "a.test", Method: "GET", URL: "http://a.test/api?q=1", URLTemplate: "/api"})
	if len(si.ch) != 1 {
		t.Fatalf("valid event not queued: %d", len(si.ch))
	}
	ev := <-si.ch
	if ev.taskID != 7 || ev.url != "http://a.test/api" || ev.status != 0 {
		t.Fatalf("queued event mangled: %+v", ev)
	}
}
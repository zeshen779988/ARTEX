// surface.go turns recorded task traffic into a queryable attack surface.
//
// The traffic recorder is deliberately passive: it stores every exchange but
// knows nothing about assets. This bridge subscribes to the recorder's post-
// commit hook and, for each distinct (method, host, URL template, parameter
// set), upserts an endpoint asset and records the host in the task scope. The
// result is that list_untested_assets/coverage finally sees the endpoints that
// were actually touched instead of only the ones a worker happened to type into
// insert_assets.
//
// It is intentionally asynchronous and lossy under pressure: recording must
// never block or fail because asset promotion is slow. Events are batched,
// deduplicated in memory, and written in small bursts.
package server

import (
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/traffic"
)

const (
	surfaceFlushInterval = 2 * time.Second
	surfaceBatchSize     = 64
	surfaceQueueSize     = 2048
	surfaceSeenCap       = 50000
)

type surfaceEvent struct {
	taskID int64
	host   string
	method string
	url    string // full URL as observed (query values kept for the first sighting)
	tmpl   string
	status int
	params []map[string]any
	key    string
}

type surfaceIngest struct {
	as *db.AssetStore
	ch chan surfaceEvent

	mu     sync.Mutex
	seen   map[string]struct{}
	scoped map[string]struct{}

	dropped atomic.Int64
	errLogs atomic.Int64
}

func newSurfaceIngest(as *db.AssetStore) *surfaceIngest {
	si := &surfaceIngest{
		as:     as,
		ch:     make(chan surfaceEvent, surfaceQueueSize),
		seen:   map[string]struct{}{},
		scoped: map[string]struct{}{},
	}
	go si.loop()
	return si
}

// Record is the traffic.RecordHook. It must stay non-blocking: the recorder
// calls it under its write lock. taskID <= 0 (global recorder) is ignored so
// chat/WebFetch research traffic does not pollute the target asset graph.
func (si *surfaceIngest) Record(taskID int64, ev traffic.RecordEvent) {
	if si == nil || si.as == nil || taskID <= 0 {
		return
	}
	if ev.Host == "" || ev.Method == "" || ev.URL == "" {
		return
	}
	if isForbiddenSurfaceHost(ev.Host) {
		return
	}
	params := extractSurfaceParams(ev)
	key := surfaceKey(taskID, ev, params)
	select {
	case si.ch <- surfaceEvent{
		taskID: taskID, host: ev.Host, method: ev.Method, url: canonicalSurfaceURL(ev),
		tmpl: ev.URLTemplate, status: ev.Status, params: params, key: key,
	}:
	default:
		if n := si.dropped.Add(1); n%200 == 1 {
			log.Printf("[surface] 队列已满，累计丢弃 %d 条录制事件（录制不受影响）", n)
		}
	}
}

func (si *surfaceIngest) loop() {
	ticker := time.NewTicker(surfaceFlushInterval)
	defer ticker.Stop()
	batch := make([]surfaceEvent, 0, surfaceBatchSize)
	flush := func() {
		if len(batch) == 0 {
			return
		}
		si.flush(batch)
		batch = batch[:0]
	}
	for {
		select {
		case ev := <-si.ch:
			if si.firstSight(ev.key) {
				batch = append(batch, ev)
			}
			if len(batch) >= surfaceBatchSize {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}

func (si *surfaceIngest) firstSight(key string) bool {
	si.mu.Lock()
	defer si.mu.Unlock()
	if _, ok := si.seen[key]; ok {
		return false
	}
	if len(si.seen) >= surfaceSeenCap {
		si.seen = map[string]struct{}{}
	}
	si.seen[key] = struct{}{}
	return true
}

func (si *surfaceIngest) firstScope(key string) bool {
	si.mu.Lock()
	defer si.mu.Unlock()
	if _, ok := si.scoped[key]; ok {
		return false
	}
	if len(si.scoped) >= surfaceSeenCap {
		si.scoped = map[string]struct{}{}
	}
	si.scoped[key] = struct{}{}
	return true
}

func (si *surfaceIngest) flush(batch []surfaceEvent) {
	for _, ev := range batch {
		if _, err := si.as.UpsertEndpoint(db.UpsertEndpointReq{
			URL: ev.url, Method: ev.method, Params: ev.params, TaskID: ev.taskID,
		}); err != nil {
			if n := si.errLogs.Add(1); n <= 10 {
				log.Printf("[surface] 端点入库失败 %s %s: %v", ev.method, ev.url, err)
			}
			continue
		}
		// Task scope is the coverage denominator. One subdomain scope row per
		// task+host is enough; upsertTaskScope is idempotent but this avoids a
		// write per endpoint.
		scopeKey := fmt.Sprintf("%d|%s", ev.taskID, strings.ToLower(ev.host))
		if si.firstScope(scopeKey) {
			_ = si.as.AddAutoScope(ev.taskID, "endpoint", ev.host, ev.url, "")
		}
	}
}

// canonicalSurfaceURL collapses query values and dynamic path segments so one
// endpoint template is one asset row: scheme://host + url_template.
func canonicalSurfaceURL(ev traffic.RecordEvent) string {
	u, err := url.Parse(ev.URL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ev.URL
	}
	tmpl := ev.URLTemplate
	if tmpl == "" {
		tmpl = db.TemplatePath(u.EscapedPath())
	}
	if tmpl == "" {
		tmpl = "/"
	}
	return u.Scheme + "://" + u.Host + tmpl
}

func surfaceKey(taskID int64, ev traffic.RecordEvent, params []map[string]any) string {
	names := make([]string, 0, len(params))
	for _, p := range params {
		names = append(names, fmt.Sprint(p["location"])+":"+fmt.Sprint(p["name"]))
	}
	sort.Strings(names)
	tmpl := ev.URLTemplate
	if tmpl == "" {
		if u, err := url.Parse(ev.URL); err == nil && u.Scheme != "" && u.Host != "" {
			tmpl = db.TemplatePath(u.EscapedPath())
		}
	}
	return fmt.Sprintf("%d|%s|%s|%s|%s", taskID, strings.ToUpper(ev.Method), strings.ToLower(ev.Host), tmpl, strings.Join(names, ","))
}

// extractSurfaceParams names the inputs a request carries, never their values.
// Locations mirror what workers see in Burp: query/body/cookie.
func extractSurfaceParams(ev traffic.RecordEvent) []map[string]any {
	seen := map[string]bool{}
	out := make([]map[string]any, 0, 8)
	add := func(name, location string) {
		name = strings.TrimSpace(name)
		if name == "" {
			return
		}
		k := location + ":" + name
		if seen[k] {
			return
		}
		seen[k] = true
		out = append(out, map[string]any{"name": name, "location": location})
	}
	if u, err := url.Parse(ev.URL); err == nil {
		for name := range u.Query() {
			add(name, "query")
		}
	}
	ct := strings.ToLower(ev.ContentType)
	switch {
	case strings.Contains(ct, "json") && len(ev.RequestBody) > 0:
		var obj map[string]json.RawMessage
		if json.Unmarshal(ev.RequestBody, &obj) == nil {
			for name := range obj {
				add(name, "body")
			}
		}
	case strings.Contains(ct, "x-www-form-urlencoded") && len(ev.RequestBody) > 0:
		if vals, err := url.ParseQuery(string(ev.RequestBody)); err == nil {
			for name := range vals {
				add(name, "body")
			}
		}
	}
	for _, part := range strings.Split(ev.Cookie, ";") {
		if i := strings.IndexByte(part, '='); i > 0 {
			add(strings.TrimSpace(part[:i]), "cookie")
		}
	}
	return out
}

// isForbiddenSurfaceHost enforces the operator's government-target boundary on
// the passive promotion path too. The recorder may see such traffic only if a
// caller bypassed the guard; never turn it into an asset.
func isForbiddenSurfaceHost(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	for _, suffix := range []string{".gov.cn", ".gov", ".mil.cn", ".gov.hk", ".gov.mo", ".gov.tw"} {
		if h == strings.TrimPrefix(suffix, ".") || strings.HasSuffix(h, suffix) {
			return true
		}
	}
	return false
}

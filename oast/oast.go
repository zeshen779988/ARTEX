// Package oast is the managed out-of-band test platform (OAST) backend: a token
// registry plus an HTTP callback endpoint mounted on the main server. Workers
// mint a unique URL with oast_mint, plant it in SSRF/XXE/RCE payloads, then call
// oast_poll to see whether a target ever dialed back — turning blind
// vulnerabilities into observable evidence.
//
// The collector is process-local and in-memory (tokens live 24h, hits are a
// bounded ring): an out-of-band hit only matters while the task is running, and
// the task graph gets the hit anchored as a fact at arrival time.
package oast

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	defaultMaxHits = 4096
	maxTokensPerTask = 128
	tokenTTL       = 24 * time.Hour
	maxBodyLog     = 4096
)

// Hit is one observed callback.
type Hit struct {
	Token      string    `json:"token"`
	TaskID     int64     `json:"task_id"`
	IntentID   int64     `json:"intent_id,omitempty"`
	Kind       string    `json:"kind"`
	Note       string    `json:"note,omitempty"`
	Method     string    `json:"method"`
	Path       string    `json:"path"`
	Query      string    `json:"query,omitempty"`
	RemoteAddr string    `json:"remote_addr"`
	UserAgent  string    `json:"user_agent,omitempty"`
	ContentType string   `json:"content_type,omitempty"`
	Body       string    `json:"body,omitempty"`
	At         time.Time `json:"at"`
	First      bool      `json:"first"` // first hit for this token
}

type tokenMeta struct {
	taskID   int64
	intentID int64
	kind     string
	note     string
	created  time.Time
	hits     int
}

// Collector is the OAST token/hit registry. Zero value is not usable; call New.
type Collector struct {
	mu      sync.Mutex
	base    string
	tokens  map[string]*tokenMeta
	hits    []Hit
	maxHits int
	now     func() time.Time
}

func New() *Collector {
	return &Collector{tokens: map[string]*tokenMeta{}, maxHits: defaultMaxHits, now: time.Now}
}

// SetBase sets the externally reachable base URL (no trailing slash), e.g.
// http://203.0.113.10:8787. Empty disables minting with an explicit error.
func (c *Collector) SetBase(base string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.base = strings.TrimRight(strings.TrimSpace(base), "/")
	c.mu.Unlock()
}

func (c *Collector) Base() string {
	if c == nil {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.base
}

// Mint issues a fresh random token attributed to taskID/intentID/kind and
// returns it with its callback URL.
func (c *Collector) Mint(taskID, intentID int64, kind, note string) (token, callbackURL string, err error) {
	if c == nil {
		return "", "", errors.New("OAST 未启用")
	}
	if taskID <= 0 {
		return "", "", errors.New("OAST 只能在任务运行中使用")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pruneLocked()
	if c.base == "" {
		return "", "", errors.New("OAST 未配置对外基址：设置环境变量 ARTEX_OAST_PUBLIC（如 http://203.0.113.10:8787），并确保目标机器连得到该地址")
	}
	perTask := 0
	for _, m := range c.tokens {
		if m.taskID == taskID {
			perTask++
		}
	}
	if perTask >= maxTokensPerTask {
		return "", "", fmt.Errorf("本任务已铸造 %d 个 OAST token（上限 %d），请复用已有 token", perTask, maxTokensPerTask)
	}
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", "", fmt.Errorf("生成 token 失败: %w", err)
	}
	token = hex.EncodeToString(raw[:])
	if kind == "" {
		kind = "other"
	}
	c.tokens[token] = &tokenMeta{taskID: taskID, intentID: intentID, kind: kind, note: note, created: c.now()}
	return token, c.base + "/o/" + token, nil
}

// Record attributes one callback request to its token. The body is read here so
// the HTTP handler can answer immediately afterwards.
func (c *Collector) Record(r *http.Request) (Hit, bool) {
	if c == nil || r == nil {
		return Hit{}, false
	}
	token := tokenFromPath(r.URL.Path)
	if token == "" {
		return Hit{}, false
	}
	var body string
	if r.Body != nil {
		if b, err := io.ReadAll(io.LimitReader(r.Body, maxBodyLog)); err == nil {
			body = string(b)
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	meta := c.tokens[token]
	if meta == nil {
		return Hit{}, false
	}
	remote := r.RemoteAddr
	if h, _, err := net.SplitHostPort(remote); err == nil {
		remote = h
	}
	meta.hits++
	h := Hit{
		Token: token, TaskID: meta.taskID, IntentID: meta.intentID, Kind: meta.kind, Note: meta.note,
		Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery,
		RemoteAddr: remote, UserAgent: clip(r.UserAgent(), 300),
		ContentType: clip(r.Header.Get("Content-Type"), 120), Body: clip(body, maxBodyLog),
		At: c.now(), First: meta.hits == 1,
	}
	c.hits = append(c.hits, h)
	if len(c.hits) > c.maxHits {
		c.hits = append([]Hit(nil), c.hits[len(c.hits)-c.maxHits:]...)
	}
	return h, true
}

// Poll returns the task's hits, newest last, optionally filtered by token and a
// lower time bound.
func (c *Collector) Poll(taskID int64, token string, since time.Time, limit int) []Hit {
	if c == nil || taskID <= 0 {
		return nil
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]Hit, 0, 8)
	for _, h := range c.hits {
		if h.TaskID != taskID {
			continue
		}
		if token != "" && h.Token != token {
			continue
		}
		if !since.IsZero() && h.At.Before(since) {
			continue
		}
		out = append(out, h)
	}
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}

// TokenInfo reports how many hits a token has seen (used by tools to say
// "nothing yet" vs "unknown token").
func (c *Collector) TokenInfo(token string) (taskID int64, hits int, ok bool) {
	if c == nil {
		return 0, 0, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	m := c.tokens[token]
	if m == nil {
		return 0, 0, false
	}
	return m.taskID, m.hits, true
}

func (c *Collector) pruneLocked() {
	cut := c.now().Add(-tokenTTL)
	for t, m := range c.tokens {
		if m.created.Before(cut) {
			delete(c.tokens, t)
		}
	}
}

func tokenFromPath(path string) string {
	for _, seg := range strings.Split(path, "/") {
		if len(seg) == 24 && isHex(seg) {
			return seg
		}
	}
	return ""
}

func isHex(s string) bool {
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
		case r >= 'a' && r <= 'f':
		default:
			return false
		}
	}
	return true
}

func clip(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}
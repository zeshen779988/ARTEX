package agent

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Autumn-27/artex/guard"
	actool "github.com/Autumn-27/norma/tool"
)

const (
	maxHTTPToolBody = 512 * 1024
	maxProbePreview = 600
)

var httpTitleRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

type httpProbeResult struct {
	Status    int               `json:"status"`
	Headers   map[string]string `json:"headers"`
	Body      string            `json:"body"`
	BodyLen   int               `json:"body_len"`
	Truncated bool              `json:"truncated"`
	ElapsedMs int64             `json:"elapsed_ms"`
	FinalURL  string            `json:"final_url,omitempty"`
	Title     string            `json:"title,omitempty"`
	BodyHash  string            `json:"body_sha256"`
}

// httpRequest is a Burp-Repeater primitive: exact method/URL/headers/body, raw
// status/headers/body back, routed through the recording proxy so every call is
// captured as traffic evidence automatically.
func (t *ToolSet) httpRequest() actool.CoreTool {
	return writeTool(
		"http_request",
		"发送一次精确的 HTTP 请求（Burp Repeater 原语）：可完全控制 method/URL/headers/body，返回原始状态码、响应头、响应体（上限 512KB）与耗时。请求走录制代理，自动进流量库，可再用 traffic_search 定位。目标必须先过政府禁区与 task_scope 校验。",
		obj(map[string]any{
			"url":              str("完整 URL（http/https，必填）"),
			"method":           str("HTTP 方法，默认 GET"),
			"headers":          map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "请求头键值对（可选）"},
			"body":             str("请求体原始字符串（可选）"),
			"content_type":     str("Content-Type（可选；body 非空且 headers 未指定时使用）"),
			"timeout_seconds":  intp("超时秒数，默认 20，最大 60"),
			"follow_redirects": map[string]any{"type": "boolean", "description": "是否跟随 3xx 重定向，默认 false（便于观察原始响应）"},
		}),
		func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			var a struct {
				URL             string            `json:"url"`
				Method          string            `json:"method"`
				Headers         map[string]string `json:"headers"`
				Body            string            `json:"body"`
				ContentType     string            `json:"content_type"`
				TimeoutSeconds  int               `json:"timeout_seconds"`
				FollowRedirects bool              `json:"follow_redirects"`
			}
			_ = json.Unmarshal(in, &a)
			if strings.TrimSpace(a.URL) == "" {
				return actool.Errorf("url 为必填参数"), nil
			}
			if err := t.checkHTTPTarget(a.URL); err != nil {
				return actool.Errorf(err.Error()), nil
			}
			if a.Method == "" {
				a.Method = http.MethodGet
			}
			res, err := t.doProbe(ctx, a.URL, a.Method, a.Headers, a.Body, a.ContentType, a.TimeoutSeconds, a.FollowRedirects)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			return jsonResult(res)
		},
	)
}

// diffProbe sends a benign and an attack request and reports a structured diff.
// It turns fake-200 / soft-404 / uniform-WAF-page judgment from prompt prose into
// byte-level evidence, and supports a marker for reflected/OOB-style checks.
func (t *ToolSet) diffProbe() actool.CoreTool {
	return writeTool(
		"diff_probe",
		"差分探测：对同一 URL 发送良性请求与攻击请求（可各带不同 body），返回两者的状态码/长度/标题/哈希/耗时/相似度与结构化差异。用于判定假 200、软 404、统一拦截页、参数是否进入应用层；可选 marker 检查攻击响应是否独有回显。两个请求都走录制代理并自动留痕。",
		obj(map[string]any{
			"url":              str("完整 URL（必填）"),
			"method":           str("HTTP 方法，默认 GET"),
			"headers":          map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "两边共用的请求头（可选）"},
			"benign_body":      str("良性请求体（可选）"),
			"attack_body":      str("攻击请求体（可选）"),
			"content_type":     str("Content-Type（可选）"),
			"marker":           str("可选标记串：若只出现在攻击响应中，视为强阳性信号（如随机 canary）"),
			"timeout_seconds":  intp("单次超时秒数，默认 20，最大 60"),
			"follow_redirects": map[string]any{"type": "boolean", "description": "是否跟随 3xx 重定向，默认 false"},
		}),
		func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			var a struct {
				URL             string            `json:"url"`
				Method          string            `json:"method"`
				Headers         map[string]string `json:"headers"`
				BenignBody      string            `json:"benign_body"`
				AttackBody      string            `json:"attack_body"`
				ContentType     string            `json:"content_type"`
				Marker          string            `json:"marker"`
				TimeoutSeconds  int               `json:"timeout_seconds"`
				FollowRedirects bool              `json:"follow_redirects"`
			}
			_ = json.Unmarshal(in, &a)
			if strings.TrimSpace(a.URL) == "" {
				return actool.Errorf("url 为必填参数"), nil
			}
			if err := t.checkHTTPTarget(a.URL); err != nil {
				return actool.Errorf(err.Error()), nil
			}
			if a.Method == "" {
				a.Method = http.MethodGet
			}
			benign, err := t.doProbe(ctx, a.URL, a.Method, a.Headers, a.BenignBody, a.ContentType, a.TimeoutSeconds, a.FollowRedirects)
			if err != nil {
				return actool.Errorf("良性请求失败: " + err.Error()), nil
			}
			attack, err := t.doProbe(ctx, a.URL, a.Method, a.Headers, a.AttackBody, a.ContentType, a.TimeoutSeconds, a.FollowRedirects)
			if err != nil {
				return actool.Errorf("攻击请求失败: " + err.Error()), nil
			}
			similarity := 0.0
			if benign.Body != "" || attack.Body != "" {
				similarity = bigramDice(clipRunes(normalizeStuckOutput(benign.Body), 4000), clipRunes(normalizeStuckOutput(attack.Body), 4000))
			}
			markerBenign := a.Marker != "" && strings.Contains(benign.Body, a.Marker)
			markerAttack := a.Marker != "" && strings.Contains(attack.Body, a.Marker)
			verdict := diffVerdict(benign, attack, similarity, a.Marker, markerBenign, markerAttack)
			return jsonResult(map[string]any{
				"url": a.URL, "method": strings.ToUpper(a.Method),
				"benign": compactProbe(benign), "attack": compactProbe(attack),
				"diff": map[string]any{
					"status_equal":     benign.Status == attack.Status,
					"length_delta":     attack.BodyLen - benign.BodyLen,
					"hash_equal":       benign.BodyHash == attack.BodyHash,
					"title_equal":      benign.Title == attack.Title,
					"elapsed_delta_ms": attack.ElapsedMs - benign.ElapsedMs,
					"similarity":       round2(similarity),
				},
				"marker":        a.Marker,
				"marker_benign": markerBenign,
				"marker_attack": markerAttack,
				"verdict_hint":  verdict,
			})
		},
	)
}

func (t *ToolSet) doProbe(ctx context.Context, rawURL, method string, headers map[string]string, body, contentType string, timeoutSeconds int, follow bool) (*httpProbeResult, error) {
	client, err := t.probeClient(timeoutSeconds, follow)
	if err != nil {
		return nil, err
	}
	var rdr io.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, strings.ToUpper(method), rawURL, rdr)
	if err != nil {
		return nil, fmt.Errorf("构造请求失败: %w", err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if contentType != "" && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", contentType)
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36")
	}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求失败: %w", err)
	}
	defer resp.Body.Close()
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, maxHTTPToolBody+1))
	if readErr != nil {
		return nil, fmt.Errorf("读取响应失败: %w", readErr)
	}
	truncated := len(raw) > maxHTTPToolBody
	if truncated {
		raw = raw[:maxHTTPToolBody]
	}
	h := sha256.Sum256(raw)
	out := &httpProbeResult{
		Status: resp.StatusCode, Headers: map[string]string{}, BodyLen: len(raw),
		Truncated: truncated, ElapsedMs: time.Since(start).Milliseconds(),
		FinalURL: resp.Request.URL.String(), BodyHash: hex.EncodeToString(h[:8]),
	}
	for k, vals := range resp.Header {
		out.Headers[k] = clipRunes(strings.Join(vals, ", "), 300)
	}
	if utf8.Valid(raw) {
		out.Body = string(raw)
	} else {
		out.Body = "[二进制响应，前 512 字节 hex] " + hex.EncodeToString(raw[:minInt(len(raw), 512)])
	}
	if m := httpTitleRe.FindStringSubmatch(out.Body); len(m) == 2 {
		out.Title = clipRunes(strings.Join(strings.Fields(stripHTMLTags(m[1])), " "), 160)
	}
	return out, nil
}

func (t *ToolSet) probeClient(timeoutSeconds int, follow bool) (*http.Client, error) {
	if timeoutSeconds <= 0 {
		timeoutSeconds = 20
	}
	if timeoutSeconds > 60 {
		timeoutSeconds = 60
	}
	tr := &http.Transport{Proxy: http.ProxyFromEnvironment}
	if t.httpProxy != "" {
		u, err := url.Parse(t.httpProxy)
		if err != nil {
			return nil, fmt.Errorf("代理地址无效: %w", err)
		}
		tr.Proxy = http.ProxyURL(u)
	}
	if t.httpCA != "" {
		if pem, err := os.ReadFile(t.httpCA); err == nil {
			pool := x509.NewCertPool()
			if pool.AppendCertsFromPEM(pem) {
				tr.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
			}
		}
	}
	client := &http.Client{Timeout: time.Duration(timeoutSeconds) * time.Second, Transport: tr}
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if isForbiddenAgentHost(req.URL.Hostname()) {
			return fmt.Errorf("重定向到操作者禁区，已阻断")
		}
		if !follow {
			return http.ErrUseLastResponse
		}
		if len(via) >= 5 {
			return fmt.Errorf("重定向过多")
		}
		return nil
	}
	return client, nil
}

// checkHTTPTarget enforces the operator's government-target boundary and the
// task's authorized scope before any raw request leaves the tool. ScopeUnknown
// (no rules registered) keeps the platform's existing fail-open semantics.
func (t *ToolSet) checkHTTPTarget(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" {
		return fmt.Errorf("无效 URL: %s", rawURL)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("只允许 http/https URL")
	}
	host := u.Hostname()
	if isForbiddenAgentHost(host) {
		return fmt.Errorf("该目标属于操作者设定的禁区（政府/军队域名），已拒绝")
	}
	if t.as == nil || t.taskID <= 0 {
		return nil
	}
	rows, err := t.as.ListTaskScope(t.taskID)
	if err != nil || len(rows) == 0 {
		return nil
	}
	rules := make([]guard.ScopeRule, 0, len(rows))
	for _, r := range rows {
		switch r.Kind {
		case "root_domain", "subdomain":
			if r.Domain != "" {
				rules = append(rules, guard.ScopeRule{Kind: "domain", Value: r.Domain})
			}
		case "ip", "cidr":
			if r.Net != "" {
				rules = append(rules, guard.ScopeRule{Kind: "cidr", Value: r.Net})
			}
		case "icp":
			if r.Value != "" {
				rules = append(rules, guard.ScopeRule{Kind: "icp", Value: r.Value})
			}
		}
	}
	if len(rules) == 0 {
		return nil
	}
	if guard.NewScopeMatcher(rules).Check(host) == guard.ScopeOut {
		return fmt.Errorf("目标 %s 不在 task_scope 内；先用 add_task_scope 登记或改用已授权目标", host)
	}
	return nil
}

func isForbiddenAgentHost(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	for _, suffix := range []string{".gov.cn", ".gov", ".mil.cn", ".gov.hk", ".gov.mo", ".gov.tw"} {
		if h == strings.TrimPrefix(suffix, ".") || strings.HasSuffix(h, suffix) {
			return true
		}
	}
	return false
}

func diffVerdict(benign, attack *httpProbeResult, similarity float64, marker string, markerBenign, markerAttack bool) string {
	if marker != "" && markerAttack && !markerBenign {
		return "marker 只在攻击响应中出现：强阳性，优先人工复核并写 finding"
	}
	if benign.Status == attack.Status && benign.BodyLen == attack.BodyLen &&
		benign.BodyHash == attack.BodyHash && similarity >= 0.98 {
		return "响应完全同质：疑似统一拦截/假 200/参数未进入应用层；不要据此判定漏洞"
	}
	if benign.Status != attack.Status || similarity < 0.90 {
		return "存在可观察差异：值得进一步做多样本/时延/回显验证"
	}
	return "差异轻微：增加样本或换判别维度（报错/时延/带外）"
}

func compactProbe(p *httpProbeResult) map[string]any {
	if p == nil {
		return nil
	}
	body := p.Body
	if len(body) > maxProbePreview*4 {
		body = clipRunes(body, maxProbePreview*4)
	}
	return map[string]any{
		"status": p.Status, "body_len": p.BodyLen, "truncated": p.Truncated,
		"elapsed_ms": p.ElapsedMs, "title": p.Title, "body_sha256": p.BodyHash,
		"body_preview": clipRunes(body, maxProbePreview),
	}
}

func stripHTMLTags(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
		case !inTag:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func clipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func round2(f float64) float64 {
	return float64(int(f*100+0.5)) / 100
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

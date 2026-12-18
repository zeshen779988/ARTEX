package traffic

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	actool "github.com/Autumn-27/norma/tool"
	"github.com/Autumn-27/norma/permission"
)

const (
	replayMaxBody = 1024 * 1024 // request body cap for replay
	replayMaxResp = 512 * 1024  // response capture cap
)

// ReplayReq describes one edit-and-resend of a recorded exchange. Zero-value
// overrides keep the recorded request as-is.
type ReplayReq struct {
	ID          string            `json:"id"`
	Method      string            `json:"method,omitempty"`
	URL         string            `json:"url,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	DropHeaders []string          `json:"drop_headers,omitempty"`
	Body        *string           `json:"body,omitempty"`
	Follow      bool              `json:"follow_redirects,omitempty"`
}

type replayOriginal struct {
	method   string
	rawURL   string
	headers  map[string]string
	body     []byte
	status   int
	respBody []byte
	respHash string
}

// loadReplay reads one exchange and reconstructs a replayable request. Bodies
// that spilled to the blob store are fetched in full (capped).
func (t *Traffic) loadReplay(id string) (*replayOriginal, error) {
	var method, rawURL, rel string
	var status, reqLen, respLen int
	if err := t.db.QueryRow(`SELECT method,url,path,status,req_len,resp_len FROM exchanges WHERE id=?`, id).
		Scan(&method, &rawURL, &rel, &status, &reqLen, &respLen); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("流量 %s 不存在", id)
		}
		return nil, err
	}
	var reqHead, respHead string
	var reqBody, respBody []byte
	var reqBlob, respBlob sql.NullString
	err := t.db.QueryRow(`SELECT req_head,req_body,req_blob,resp_head,resp_body,resp_blob
FROM exchange_bodies WHERE id=?`, id).Scan(&reqHead, &reqBody, &reqBlob, &respHead, &respBody, &respBlob)
	if errors.Is(err, sql.ErrNoRows) {
		if strings.TrimSpace(rel) == "" {
			return nil, fmt.Errorf("流量 %s 无正文记录", id)
		}
		rb, _ := os.ReadFile(filepath.Join(t.dir, rel, "request.http"))
		pb, _ := os.ReadFile(filepath.Join(t.dir, rel, "response.http"))
		reqHead, reqBody = splitRawHTTP(string(rb))
		respHead, respBody = splitRawHTTP(string(pb))
	} else if err != nil {
		return nil, err
	}
	_ = respHead
	if reqBlob.Valid && reqBlob.String != "" {
		if full, _, e := t.BlobRange(reqBlob.String, 0, int64(minReplay(reqLen, replayMaxBody))); e == nil {
			reqBody = full
		}
	}
	if respBlob.Valid && respBlob.String != "" {
		if full, _, e := t.BlobRange(respBlob.String, 0, int64(minReplay(respLen, replayMaxResp))); e == nil {
			respBody = full
		}
	}
	h := sha256.Sum256(respBody)
	return &replayOriginal{
		method: method, rawURL: rawURL, headers: parseRawHeaders(reqHead), body: reqBody,
		status: status, respBody: respBody, respHash: hex.EncodeToString(h[:8]),
	}, nil
}

// Replay resends a recorded exchange through this store's own recording proxy,
// so the replay is captured as fresh traffic too. Overrides replace method/URL/
// headers/body; the result carries a structured diff against the recorded
// response (status / length / hash), which is what turns "looks different" into
// evidence.
func (t *Traffic) Replay(ctx context.Context, req ReplayReq) (map[string]any, error) {
	id := strings.TrimSpace(req.ID)
	if id == "" {
		return nil, fmt.Errorf("id 为必填参数（traffic_search 返回的流量 id）")
	}
	orig, err := t.loadReplay(id)
	if err != nil {
		return nil, err
	}
	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = orig.method
	}
	rawURL := strings.TrimSpace(req.URL)
	if rawURL == "" {
		rawURL = orig.rawURL
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, fmt.Errorf("无效的重放 URL: %s", rawURL)
	}
	if isForbiddenReplayHost(u.Hostname()) {
		return nil, fmt.Errorf("该目标属于操作者设定的禁区（政府/军队域名），已拒绝")
	}
	headers := map[string]string{}
	for k, v := range orig.headers {
		headers[http.CanonicalHeaderKey(k)] = v
	}
	for k, v := range req.Headers {
		headers[http.CanonicalHeaderKey(k)] = v
	}
	// Connection-level headers belong to the transport, not the application.
	for _, h := range []string{"Host", "Content-Length", "Transfer-Encoding", "Connection", "Proxy-Connection", "Accept-Encoding"} {
		delete(headers, h)
	}
	for _, h := range req.DropHeaders {
		delete(headers, http.CanonicalHeaderKey(strings.TrimSpace(h)))
	}
	body := orig.body
	if req.Body != nil {
		body = []byte(*req.Body)
	}

	proxyU, err := url.Parse(t.ProxyAddr())
	if err != nil {
		return nil, fmt.Errorf("代理地址无效: %w", err)
	}
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if pem, rerr := os.ReadFile(t.CACertPath()); rerr == nil {
		pool, _ := x509.SystemCertPool()
		if pool == nil {
			pool = x509.NewCertPool()
		}
		if pool.AppendCertsFromPEM(pem) {
			tlsCfg.RootCAs = pool
		}
	}
	client := &http.Client{
		Timeout:   30 * time.Second,
		Transport: &http.Transport{Proxy: http.ProxyURL(proxyU), TLSClientConfig: tlsCfg},
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if isForbiddenReplayHost(r.URL.Hostname()) {
				return fmt.Errorf("重定向到操作者禁区，已阻断")
			}
			if !req.Follow {
				return http.ErrUseLastResponse
			}
			if len(via) >= 5 {
				return fmt.Errorf("重定向过多")
			}
			return nil
		},
	}
	var rdr io.Reader
	if len(body) > 0 {
		rdr = bytes.NewReader(body)
	}
	hreq, err := http.NewRequestWithContext(ctx, method, rawURL, rdr)
	if err != nil {
		return nil, fmt.Errorf("构造请求失败: %w", err)
	}
	for k, v := range headers {
		hreq.Header.Set(k, v)
	}
	start := time.Now()
	resp, err := client.Do(hreq)
	if err != nil {
		return nil, fmt.Errorf("重放失败: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, replayMaxResp+1))
	if err != nil {
		return nil, fmt.Errorf("读取响应失败: %w", err)
	}
	truncated := len(raw) > replayMaxResp
	if truncated {
		raw = raw[:replayMaxResp]
	}
	h := sha256.Sum256(raw)
	replayHash := hex.EncodeToString(h[:8])
	preview := string(raw)
	if len(preview) > 1200 {
		preview = preview[:1200] + " …"
	}
	equal := orig.respHash == replayHash && len(orig.respBody) == len(raw)
	out := map[string]any{
		"id": id,
		"request": map[string]any{
			"method": method, "url": rawURL, "body_len": len(body), "header_count": len(headers),
			"edited": req.Method != "" || req.URL != "" || req.Body != nil || len(req.Headers) > 0 || len(req.DropHeaders) > 0,
		},
		"response": map[string]any{
			"status": resp.StatusCode, "body_len": len(raw), "truncated": truncated,
			"elapsed_ms": time.Since(start).Milliseconds(), "body_sha256": replayHash,
			"body_preview": preview,
		},
		"original": map[string]any{
			"status": orig.status, "body_len": len(orig.respBody), "body_sha256": orig.respHash,
		},
		"diff": map[string]any{
			"status_equal": orig.status == resp.StatusCode,
			"body_equal":   equal,
			"length_delta": len(raw) - len(orig.respBody),
		},
		"note": "重放请求已再次经过录制代理，可在 traffic_search 里看到新条目。",
	}
	return out, nil
}

func splitRawHTTP(raw string) (head string, body []byte) {
	if i := strings.Index(raw, "\r\n\r\n"); i >= 0 {
		return raw[:i], []byte(raw[i+4:])
	}
	if i := strings.Index(raw, "\n\n"); i >= 0 {
		return raw[:i], []byte(raw[i+2:])
	}
	return raw, nil
}

// parseRawHeaders turns a raw request head into a header map, skipping the
// request line. Duplicate names are comma-joined.
func parseRawHeaders(head string) map[string]string {
	out := map[string]string{}
	lines := strings.Split(strings.ReplaceAll(head, "\r\n", "\n"), "\n")
	for i, line := range lines {
		if i == 0 || strings.TrimSpace(line) == "" {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if k == "" {
			continue
		}
		if prev, exists := out[k]; exists {
			out[k] = prev + ", " + v
		} else {
			out[k] = v
		}
	}
	return out
}

func isForbiddenReplayHost(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	for _, suffix := range []string{".gov.cn", ".gov", ".mil.cn", ".gov.hk", ".gov.mo", ".gov.tw"} {
		if h == strings.TrimPrefix(suffix, ".") || strings.HasSuffix(h, suffix) {
			return true
		}
	}
	return false
}

func minReplay(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// replayTool builds the traffic_replay tool bound to the store resolver.
func replayTool(resolve func(context.Context) *Traffic) actool.CoreTool {
	if resolve == nil {
		resolve = func(context.Context) *Traffic { return nil }
	}
	return actool.Build(actool.Spec{
		Name: "traffic_replay",
		Description: "重放一条已抓流量（可改 method/URL/headers/body），返回重放响应与「相对于原始响应」的结构化差异（状态码/长度/正文哈希是否一致）。" +
			"重放同样经过录制代理，会自动产生一条新流量。适合在已抓到的请求上做参数篡改、鉴权替换、绕过验证，而不必手工重抄整个请求。目标不得属于操作者设定的政府/军队禁区。",
		Schema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"id":          map[string]any{"type": "string", "description": "traffic_search 返回的流量 id（必填）"},
				"method":      map[string]any{"type": "string", "description": "覆盖 HTTP 方法（可选，默认沿用原请求）"},
				"url":         map[string]any{"type": "string", "description": "覆盖完整 URL（可选，默认沿用原请求）"},
				"headers":     map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "新增/覆盖的请求头（可选）"},
				"drop_headers": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "要删除的请求头名（可选）"},
				"body":         map[string]any{"type": "string", "description": "覆盖请求体原文（可选；传空串表示清空请求体）"},
				"follow_redirects": map[string]any{"type": "boolean", "description": "是否跟随 3xx，默认 false（保持与原始抓包一致）"},
			},
			"required": []any{"id"},
		},
		ReadOnly:    func(json.RawMessage) bool { return false },
		Permissions: func(context.Context, json.RawMessage, permission.Context) permission.Decision { return permission.Allowed() },
		Run: func(ctx context.Context, in json.RawMessage, _ *actool.ToolContext) (actool.Result, error) {
			var req ReplayReq
			if err := json.Unmarshal(in, &req); err != nil {
				return actool.Errorf("参数解析失败: " + err.Error()), nil
			}
			tr := resolve(ctx)
			if tr == nil {
				return actool.Errorf("流量存储不可用"), nil
			}
			out, err := tr.Replay(ctx, req)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			b, _ := json.Marshal(out)
			return actool.Text(string(b)), nil
		},
	})
}
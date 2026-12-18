package server

import (
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
)

// host-guard 关闭的是一类真实攻击面：操作者浏览器里任何一个恶意页面，都可以向
// http://127.0.0.1:8787 发跨站请求（此前 CORS 通配 * 连响应都允许读），或者用
// DNS rebinding 把自己的域名解析到回环地址后直接驱动本机 API——而这个 API 里有
// 任意命令执行（自定义工具测试）、任务调度、workspace 写文件等能力。
//
// 放行规则：回环、任意 IP 字面量、RFC 2606 保留域（example.com/.test/.invalid/
// .localhost，攻击者无法注册）以及 ARTEX_ALLOWED_HOSTS 里配置的额外域名。
// 局域网 IP 访问（如 192.168.110.175:8787）照常可用，只挡住"域名指向本机"。

var hostWarned sync.Map // host -> struct{}

// hostAllowed reports whether a Host / Origin hostname may drive the console.
func hostAllowed(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" {
		return false
	}
	if hp, _, err := net.SplitHostPort(h); err == nil {
		h = hp
	}
	h = strings.Trim(h, "[]")
	if h == "localhost" || h == "127.0.0.1" || h == "::1" {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return true
	}
	switch {
	case h == "example.com" || h == "example.net" || h == "example.org":
		return true // RFC 2606 reserved (httptest default host, not registrable)
	case strings.HasSuffix(h, ".test"),
		strings.HasSuffix(h, ".localhost"),
		strings.HasSuffix(h, ".invalid"):
		return true
	}
	for _, extra := range strings.Split(os.Getenv("ARTEX_ALLOWED_HOSTS"), ",") {
		e := strings.TrimSpace(strings.ToLower(extra))
		if e != "" && (h == e || strings.HasSuffix(h, "."+e)) {
			return true
		}
	}
	return false
}

// hostGuard rejects requests whose Host header is not allowlisted.
func hostGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hostAllowed(r.Host) {
			if _, loaded := hostWarned.LoadOrStore(strings.ToLower(r.Host), struct{}{}); !loaded {
				log.Printf("[security] 拒绝未知 Host 请求: %q（若确为合法访问域名，加入环境变量 ARTEX_ALLOWED_HOSTS）", r.Host)
			}
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// lanReadOnly is an opt-in hardening switch (ARTEX_LAN_READONLY=1): requests
// from non-loopback peers may only read (GET/HEAD/OPTIONS); anything mutating —
// task creation (which runs Bash-capable agents), custom-tool test (direct
// command execution), workspace writes, webshell/tunnel control — is rejected.
// Off by default so the no-auth LAN console keeps working as before.
func lanReadOnly(next http.Handler) http.Handler {
	if os.Getenv("ARTEX_LAN_READONLY") != "1" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		if remoteIsLoopback(r.RemoteAddr) {
			next.ServeHTTP(w, r)
			return
		}
		http.Error(w, "LAN read-only mode: mutating requests are loopback-only (unset ARTEX_LAN_READONLY to disable)", http.StatusForbidden)
	})
}

// remoteIsLoopback reports whether the request came from the local machine.
func remoteIsLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	if host == "" || host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// originAllowed reports whether a request Origin may receive CORS headers.
func originAllowed(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	return hostAllowed(u.Host)
}

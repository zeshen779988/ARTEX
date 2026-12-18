// vpnproxy.go 是「VPN 出口代理」:Windows 上跑着的 VPN / 代理客户端（Clash、
// v2rayN、Surge 等）通常在本机回环上开一个混合端口，模型请求经它出网后，
// 对端看到的就是 VPN 的出口 IP。
//
// 与另外两个代理的区别：
//   - global_proxy    → Agent 的「目标流量」（扫描/探测/curl）走它；
//   - web_search_proxy→ 只有联网搜索的请求走它；
//   - vpn_egress_proxy→ 只有 LLM（模型）请求走它，且只写端口即可。
package server

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Autumn-27/artex/traffic"
)

// normalizeVPNProxy 把用户输入的「端口」或「地址」规整成可用的代理 URL。
//
// 接受这些写法（大小写不敏感，前后空白忽略）：
//
//	7890                     → http://127.0.0.1:7890
//	:7890                    → http://127.0.0.1:7890
//	127.0.0.1:7890           → http://127.0.0.1:7890
//	socks5://127.0.0.1:7890  → 原样（协议已给）
//	http://192.168.1.9:8080  → 原样
//
// 空字符串 = 关闭（返回空，不报错）。裸端口默认按 http 处理：Clash / v2rayN 的
// 「混合端口」同时接受 HTTP 与 SOCKS5 握手，用 http:// 最省事；需要纯 SOCKS5
// 时写成 socks5://127.0.0.1:<port>。
func normalizeVPNProxy(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	// 裸端口 / :端口
	if p, err := strconv.Atoi(strings.TrimPrefix(raw, ":")); err == nil && p > 0 && p < 65536 {
		return "http://127.0.0.1:" + strconv.Itoa(p), nil
	}
	// 没有协议也没有端口号但有冒号：host:port
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := traffic.ValidateProxyURL(raw)
	if err != nil {
		return "", err
	}
	if u.Port() == "" {
		return "", fmt.Errorf("代理 %q 缺少端口", raw)
	}
	return u.String(), nil
}

// VPNProxy 返回生效中的 VPN 出口代理（空 = 未配置）。
func (m *Manager) VPNProxy() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.vpnProxy
}

// SetVPNProxy 校验、落库并即时生效。只影响 LLM 出站；调用方随后重建 agent
// 让新建的 provider 用上新的 HTTP client。
func (m *Manager) SetVPNProxy(raw string) error {
	norm, err := normalizeVPNProxy(raw)
	if err != nil {
		return err
	}
	if err := m.pg.SetSetting(settingVPNProxy, norm); err != nil {
		return err
	}
	m.mu.Lock()
	m.vpnProxy = norm
	m.mu.Unlock()
	return nil
}

// testEgressIP 经给定代理请求公网 IP 回显服务，返回看到的出口 IP。
// 走代理失败时换下一个候选地址；全部失败返回最后一个错误。
// egressProbe 是一次出口探测的结果。
type egressProbe struct {
	IP      string
	Latency time.Duration
	ViaHost string // 实际应答的回显服务，便于排查是不是某个域名被墙
}

// probeEgressIP 经给定代理请求公网 IP 回显服务，返回出口 IP 与往返耗时。
// proxyURL 为空 = 直连（用于和 VPN 出口做对照）。
func probeEgressIP(proxyURL string, timeout time.Duration) (egressProbe, error) {
	var out egressProbe
	transport := &http.Transport{}
	if proxyURL != "" {
		u, err := url.Parse(proxyURL)
		if err != nil {
			return out, fmt.Errorf("代理地址无效: %w", err)
		}
		// 空 URL 的 ProxyURL 会让 Transport 去拨 ":0"，必须只在有地址时设置。
		transport.Proxy = http.ProxyURL(u)
	}
	client := &http.Client{Timeout: timeout, Transport: transport}
	endpoints := []string{
		"https://api.ipify.org",
		"https://ifconfig.me/ip",
		"https://icanhazip.com",
	}
	var lastErr error
	for _, ep := range endpoints {
		req, rerr := http.NewRequest(http.MethodGet, ep, nil)
		if rerr != nil {
			lastErr = rerr
			continue
		}
		req.Header.Set("User-Agent", "curl/8.0")
		start := time.Now()
		resp, derr := client.Do(req)
		if derr != nil {
			lastErr = derr
			continue
		}
		body := make([]byte, 128)
		n, _ := resp.Body.Read(body)
		resp.Body.Close()
		elapsed := time.Since(start)
		ip := strings.TrimSpace(string(body[:n]))
		if resp.StatusCode == 200 && ip != "" {
			return egressProbe{IP: ip, Latency: elapsed, ViaHost: ep}, nil
		}
		lastErr = fmt.Errorf("%s 返回 HTTP %d", ep, resp.StatusCode)
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("所有出口 IP 回显服务均不可用")
	}
	return out, lastErr
}

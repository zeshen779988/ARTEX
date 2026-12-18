// vpnproxy_routes.go：「VPN 管理」页的辅助接口——保存前先实测一次出口，
// 用来确认端口填对了、VPN 真的在生效，并给出「直连 IP vs 出口 IP」的对照。
package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// pgTestEgressIP 用表单里的（未保存的）代理地址发一次出网请求，回显对端看到的 IP。
//
// 除出口 IP 与耗时外，还并发测一次直连：两者不同就说明出口确实换了，
// 相同则说明代理没生效（或被上游透传），前端据此给红/绿结论。
func (s *Server) pgTestEgressIP(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Proxy string `json:"proxy"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	norm, err := normalizeVPNProxy(req.Proxy)
	if err != nil {
		// 校验错误要回给页面看：writeErr 的响应体是 {"error": ...}。
		writeErr(w, 400, err.Error())
		return
	}

	// 直连基线：失败不算错误（本机可能完全没网），只是没有对照值。
	type directRes struct {
		ip  string
		err error
	}
	directCh := make(chan directRes, 1)
	go func() {
		p, perr := probeEgressIP("", 8*time.Second)
		directCh <- directRes{ip: p.IP, err: perr}
	}()

	probe, perr := probeEgressIP(norm, 15*time.Second)
	d := <-directCh

	resp := map[string]any{
		"proxy":     norm,
		"direct":    norm == "",
		"direct_ip": d.ip,
	}
	if perr != nil {
		resp["ok"] = false
		resp["error"] = strings.TrimSpace(perr.Error())
		writeJSON(w, 200, resp)
		return
	}
	resp["ok"] = true
	resp["ip"] = probe.IP
	resp["latency_ms"] = probe.Latency.Milliseconds()
	resp["via"] = probe.ViaHost
	// 有直连基线才判断出口是否真的换了；直连失败时不给误导性结论。
	if d.ip != "" {
		resp["ip_changed"] = d.ip != probe.IP
	}
	writeJSON(w, 200, resp)
}

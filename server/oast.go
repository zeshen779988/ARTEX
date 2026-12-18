package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/oast"
	"github.com/Autumn-27/norma/permission"
	actool "github.com/Autumn-27/norma/tool"
)

// 托管带外测试(OAST):worker 铸造带 token 的回调 URL,目标一旦回连即入库。
// 回调面挂在主监听 /o/<token>(JWT 之外,gate 放行,见 gate.go),默认基址取主
// 监听地址,外网部署用 ARTEX_OAST_PUBLIC 覆盖成目标可达地址。

func (s *Server) initOAST() {
	c := oast.New()
	if pub := strings.TrimSpace(os.Getenv("ARTEX_OAST_PUBLIC")); pub != "" {
		c.SetBase(pub)
	}
	s.oast = c
	log.Printf("[oast] 带外回调就绪: GET /o/<token>（公共基址=%q；可用 ARTEX_OAST_PUBLIC 覆盖）", c.Base())
}

// SetOASTBaseURL picks the callback base shown to targets. Precedence:
// ARTEX_OAST_PUBLIC (set before New) > ARTEX_CALLBACK_ADDR (the operator's
// target-reachable attack-host address, same variable used by reverse/tunnel) >
// the main listen address. A 0.0.0.0 listen gets a loopback placeholder.
func (s *Server) SetOASTBaseURL(addr string) {
	if s.oast == nil || strings.TrimSpace(os.Getenv("ARTEX_OAST_PUBLIC")) != "" {
		return
	}
	if cb := strings.TrimSpace(os.Getenv("ARTEX_CALLBACK_ADDR")); cb != "" && !strings.Contains(cb, "://") {
		s.oast.SetBase("http://" + cb)
		log.Printf("[oast] 回调基址取自 ARTEX_CALLBACK_ADDR: http://%s", cb)
		return
	}
	host := addr
	if strings.HasPrefix(host, "0.0.0.0") {
		host = strings.Replace(host, "0.0.0.0", "127.0.0.1", 1)
	}
	s.oast.SetBase("http://" + host)
	log.Printf("[oast] 回调基址取自主监听地址: http://%s（外网部署用 ARTEX_OAST_PUBLIC 覆盖）", host)
}

// oastHit serves the callback endpoint. Unknown tokens get a consistent 404 so
// the surface cannot be enumerated.
func (s *Server) oastHit(w http.ResponseWriter, r *http.Request) {
	if s.oast == nil {
		http.NotFound(w, r)
		return
	}
	hit, ok := s.oast.Record(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ok"))
	if hit.First {
		go s.anchorOASTHit(hit)
	}
}

// anchorOASTHit writes the first callback for a token into the task graph as a
// fact anchored to the minting intent, so the planner sees "the target called
// back" even if the worker never polls.
func (s *Server) anchorOASTHit(hit oast.Hit) {
	t := s.m.ResolveTask(strconv.FormatInt(hit.TaskID, 10))
	if t == nil || t.Store == nil {
		log.Printf("[oast] 命中但任务 %d 已不在: %s %s from %s", hit.TaskID, hit.Method, hit.Path, hit.RemoteAddr)
		return
	}
	url := hit.Path
	if hit.Query != "" {
		url += "?" + hit.Query
	}
	summary := fmt.Sprintf("带外回调命中（%s）：%s %s from %s", hit.Kind, hit.Method, url, hit.RemoteAddr)
	detail := fmt.Sprintf("token=%s ua=%s body=%s", hit.Token, hit.UserAgent, hit.Body)
	if hit.Note != "" {
		detail += "；备注：" + hit.Note
	}
	id, err := t.Store.AddNode(db.KindFact, map[string]any{
		"summary": summary, "detail": detail, "confidence": "confirmed",
	}, 8, "confirmed", "oast", nil)
	if err != nil {
		log.Printf("[oast] 写事实失败(task=%d): %v", hit.TaskID, err)
	} else if hit.IntentID > 0 {
		_ = t.Store.Link(hit.IntentID, db.RelYields, id)
	}
	if _, err := t.Store.AppendActivity(db.Activity{
		Worker: "system", Kind: "text", Tool: "oast_poll",
		Summary: summary,
		Detail:  detail,
	}); err != nil {
		log.Printf("[oast] activity 写入失败(task=%d): %v", hit.TaskID, err)
	}
}

// --- oast_mint / oast_poll host 工具(默认绑 worker) ---

func (s *Server) oastTools() []actool.CoreTool {
	allow := func(context.Context, json.RawMessage, permission.Context) permission.Decision {
		return permission.Allowed()
	}
	mint := actool.Build(actool.Spec{
		Name: "oast_mint",
		Description: "铸造一个带随机 token 的带外回调 URL（托管 OAST）。把它放进 SSRF 参数、XXE 实体、命令注入的回连命令、SQL 注入的 DNS/HTTP 外带等 payload 里；" +
			"目标一旦回连，会立刻写进探索图（fact），也可用 oast_poll 主动查看。URL 基址是平台监听地址；目标不可达时，用目标可达的平台地址/隧道替换主机部分（token 路径不变）。",
		Schema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"kind": map[string]any{"type": "string", "enum": []string{"ssrf", "xss", "rce", "xxe", "sqli", "other"}, "description": "漏洞类别（默认 other）"},
				"note": map[string]any{"type": "string", "description": "这条 token 的用途备注（可选，回连时会带出来）"},
			},
		},
		ReadOnly:    func(json.RawMessage) bool { return false },
		Permissions: allow,
		Run: func(ctx context.Context, in json.RawMessage, _ *actool.ToolContext) (actool.Result, error) {
			if s.oast == nil {
				return actool.Errorf("OAST 未启用"), nil
			}
			var a struct {
				Kind string `json:"kind"`
				Note string `json:"note"`
			}
			_ = json.Unmarshal(in, &a)
			ri := agent.RunInfoFrom(ctx)
			token, url, err := s.oast.Mint(ri.TaskID, ri.IntentID, strings.TrimSpace(a.Kind), a.Note)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			return jsonResult(map[string]any{
				"token": token,
				"url":   url,
				"hint":  "目标回连后会自动写入探索图；也可用 oast_poll 查看原始命中（来源 IP、UA、请求体）。",
			})
		},
	})
	poll := actool.Build(actool.Spec{
		Name: "oast_poll",
		Description: "查看本任务已收到的带外回调命中（方法/路径/来源 IP/UA/请求体/时间）。可只查某个 token，也可按时间窗口过滤。" +
			"返回空表示目标还没回连——换载荷/换协议（DNS→HTTP）或检查目标到平台的网络可达性，不要重复铸造同一用途的 token。",
		Schema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"token":         map[string]any{"type": "string", "description": "只看该 token 的命中（可选）"},
				"since_seconds": map[string]any{"type": "integer", "description": "只看最近 N 秒内的命中（可选，默认全部）"},
				"limit":         map[string]any{"type": "integer", "description": "最多返回条数，默认 20，最大 200"},
			},
		},
		ReadOnly:    func(json.RawMessage) bool { return true },
		Permissions: allow,
		Run: func(ctx context.Context, in json.RawMessage, _ *actool.ToolContext) (actool.Result, error) {
			if s.oast == nil {
				return actool.Errorf("OAST 未启用"), nil
			}
			var a struct {
				Token        string `json:"token"`
				SinceSeconds int    `json:"since_seconds"`
				Limit        int    `json:"limit"`
			}
			_ = json.Unmarshal(in, &a)
			ri := agent.RunInfoFrom(ctx)
			if ri.TaskID <= 0 {
				return actool.Errorf("OAST 只能在任务运行中使用"), nil
			}
			var since time.Time
			if a.SinceSeconds > 0 {
				since = time.Now().Add(-time.Duration(a.SinceSeconds) * time.Second)
			}
			if a.Token != "" {
				if tid, _, ok := s.oast.TokenInfo(a.Token); !ok || tid != ri.TaskID {
					return actool.Errorf("token 不存在或不属于本任务"), nil
				}
			}
			hits := s.oast.Poll(ri.TaskID, strings.TrimSpace(a.Token), since, a.Limit)
			if len(hits) == 0 {
				return actool.Text("暂无带外回调命中。"), nil
			}
			return jsonResult(map[string]any{"count": len(hits), "hits": hits})
		},
	})
	return []actool.CoreTool{mint, poll}
}

// seedOASTTools seeds the OAST tools bound to worker (first-insert only, like
// the other host tools, so UI edits survive restarts).
func (s *Server) seedOASTTools() {
	workerAgents, _ := json.Marshal([]string{"worker"})
	for _, t := range s.oastTools() {
		schema, _ := json.Marshal(t.InputSchema())
		if err := s.m.PG().SeedTool(t.Name(), t.Description(), schema, workerAgents); err != nil {
			log.Printf("[tools] seed %s 失败: %v", t.Name(), err)
		}
	}
}
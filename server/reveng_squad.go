// reveng_squad.go 实现「逆向 Agent 小队」:
//
//	1. 管理:四个外部 CLI Agent(Claude Code / Codex / Cursor / WorkBuddy)的调用模板、
//	   探测命令、匹配规则都可改;支持「测试连接」「匹配验证」「设为主要 Agent」;
//	2. 群聊分发:把一条消息下发给选中的 Agent(本机子进程并发执行),结果落
//	   reveng_squad_messages,页面轮询增量;可选挂一个逆向文件作为上下文。
//
// 执行器只做 argv 级调用:模板按 shell 风格切词,{prompt} 作为独立 argv 元素替换,
// 不经过 cmd.exe 拼接,避免注入与引号问题。内置默认命令在启动时按本机路径探测。
package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Autumn-27/artex/db"
)

const (
	squadInvokeTimeout = 300 * time.Second // 单次 Agent 调用上限(CLI Agent 可能很慢)
	squadCheckTimeout  = 90 * time.Second
	squadOutputCap     = 256 << 10 // 单条输出落库上限
)

// ---- REST ----

// pgListRevEngAgents 返回全部外部 Agent(主要 Agent 排最前)。
func (s *Server) pgListRevEngAgents(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	agents, err := pg.ListRevEngAgents()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"agents": agents})
}

// pgUpdateRevEngAgent 更新一个 Agent 的可编辑字段(命令模板/匹配规则/启用状态等)。
func (s *Server) pgUpdateRevEngAgent(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	key := strings.TrimSpace(r.PathValue("key"))
	if key == "" {
		writeErr(w, 400, "缺少 agent key")
		return
	}
	var req struct {
		Name          *string `json:"name"`
		Description   *string `json:"description"`
		InvokeCommand *string `json:"invoke_command"`
		CheckCommand  *string `json:"check_command"`
		ProbePrompt   *string `json:"probe_prompt"`
		MatchPattern  *string `json:"match_pattern"`
		Enabled       *bool   `json:"enabled"`
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if req.MatchPattern != nil && strings.TrimSpace(*req.MatchPattern) != "" {
		if _, err := regexp.Compile("(?i)" + *req.MatchPattern); err != nil {
			writeErr(w, 400, "match_pattern 不是合法正则: "+err.Error())
			return
		}
	}
	a, err := pg.UpdateRevEngAgent(key, db.RevEngAgentPatch{
		Name: req.Name, Description: req.Description, InvokeCommand: req.InvokeCommand,
		CheckCommand: req.CheckCommand, ProbePrompt: req.ProbePrompt, MatchPattern: req.MatchPattern,
		Enabled: req.Enabled,
	})
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if a == nil {
		writeErr(w, 404, "agent 不存在")
		return
	}
	writeJSON(w, 200, a)
}

// pgDetectRevEngAgent 按本机安装情况探测该 Agent 的默认调用/检测命令并保存。
func (s *Server) pgDetectRevEngAgent(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	key := strings.TrimSpace(r.PathValue("key"))
	invoke, check := detectCLICommand(key)
	if invoke == "" {
		writeErr(w, 404, "未识别的 agent key")
		return
	}
	a, err := pg.UpdateRevEngAgent(key, db.RevEngAgentPatch{InvokeCommand: &invoke, CheckCommand: &check})
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if a == nil {
		writeErr(w, 404, "agent 不存在")
		return
	}
	writeJSON(w, 200, a)
}

// pgCheckRevEngAgent 测试连接:原样执行 check_command,记录结果。
func (s *Server) pgCheckRevEngAgent(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	key := strings.TrimSpace(r.PathValue("key"))
	a, err := pg.GetRevEngAgentByKey(key)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if a == nil {
		writeErr(w, 404, "agent 不存在")
		return
	}
	if strings.TrimSpace(a.CheckCommand) == "" {
		writeErr(w, 400, "尚未配置检测命令,可先点「探测默认」或手动填写")
		return
	}
	out, latency, runErr := s.runCLICommand(r.Context(), s.squadWorkDir(), a.CheckCommand, "", squadCheckTimeout, nil)
	ok := runErr == nil && strings.TrimSpace(out) != ""
	msg := ""
	if runErr != nil {
		msg = runErr.Error()
	} else if !ok {
		msg = "命令执行完成但没有输出"
	}
	if err := pg.SetRevEngCheckResult(key, ok, clipForDB(out, squadOutputCap)); err != nil {
		log.Printf("[reveng-squad] save check %s: %v", key, err)
	}
	writeJSON(w, 200, map[string]any{"ok": ok, "output": out, "latency_ms": latency, "error": msg})
}

// pgVerifyRevEngAgent 匹配验证:用调用模板发探针提示词,输出命中 match_pattern 才算匹配。
func (s *Server) pgVerifyRevEngAgent(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	key := strings.TrimSpace(r.PathValue("key"))
	a, err := pg.GetRevEngAgentByKey(key)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if a == nil {
		writeErr(w, 404, "agent 不存在")
		return
	}
	if strings.TrimSpace(a.InvokeCommand) == "" {
		writeErr(w, 400, "尚未配置调用命令,可先点「探测默认」或手动填写")
		return
	}
	probe := strings.TrimSpace(a.ProbePrompt)
	if probe == "" {
		probe = "用一个英文单词回答你的产品名称。"
	}
	out, latency, runErr := s.runCLICommand(r.Context(), s.squadWorkDir(), a.InvokeCommand, probe, squadInvokeTimeout, nil)
	matched := false
	if strings.TrimSpace(a.MatchPattern) != "" {
		if re, err := regexp.Compile("(?i)" + a.MatchPattern); err == nil {
			matched = re.MatchString(out)
		}
	} else {
		matched = strings.TrimSpace(out) != ""
	}
	authFailed := runErr == nil && cliAuthFailure(out)
	if authFailed {
		matched = false
	}
	ok := runErr == nil && matched
	msg := ""
	switch {
	case runErr != nil:
		msg = runErr.Error()
	case authFailed:
		msg = "该 CLI 尚未登录或鉴权失败,请先在对应工具里完成登录(如 cursor-agent login / codebuddy /login)"
	case !matched:
		msg = "输出未命中匹配规则(" + a.MatchPattern + "),请确认该 CLI 确实是对应产品,或调整匹配正则"
	}
	if err := pg.SetRevEngMatchResult(key, ok, clipForDB(out, squadOutputCap)); err != nil {
		log.Printf("[reveng-squad] save verify %s: %v", key, err)
	}
	writeJSON(w, 200, map[string]any{"ok": ok, "matched": matched, "output": out, "latency_ms": latency, "error": msg})
}

// pgSetRevEngPrimary 设置主要 Agent(独占)。
func (s *Server) pgSetRevEngPrimary(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	key := strings.TrimSpace(r.PathValue("key"))
	a, err := pg.SetRevEngPrimary(key)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, a)
}

// pgListSquadMessages 返回增量消息:新 id + 最近更新的行(执行状态/输出原地变化),
// 附带 running 与服务器时间(下一次轮询的 updatedSince 锚点)。
func (s *Server) pgListSquadMessages(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	tsMs, _ := strconv.ParseInt(r.URL.Query().Get("ts"), 10, 64)
	updatedSince := time.Unix(0, 0)
	if tsMs > 0 {
		updatedSince = time.UnixMilli(tsMs)
	}
	items, err := pg.ListSquadMessages(since, updatedSince, 500)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	running, err := pg.SquadRunningCount()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"messages": items, "running": running > 0, "server_time": time.Now().UnixMilli()})
}

// pgSendSquadMessage 把一条消息下发给小队,两种模式:
//
//   - relay(默认):接力式群聊。主指挥先出计划 → 成员按顺序接力执行(每个成员都带上
//     主指挥计划与前面全部队友产出,互相看得到发生了什么)→ 主指挥看完全队产出做
//     最终决策。每个环节即时落库,流式输出每 1.5s 回写,页面轮询即见"思考发在群里"。
//   - broadcast:各 Agent 并发独立回答(旧行为)。
func (s *Server) pgSendSquadMessage(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	var req struct {
		Message   string   `json:"message"`
		AgentKeys []string `json:"agent_keys"` // 空 = 全部启用的 Agent
		SessionID int64    `json:"session_id"` // 可选:挂一个逆向文件作为上下文
		Mode      string   `json:"mode"`       // relay(默认)/ broadcast
	}
	if err := decode(r, &req); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	msg := strings.TrimSpace(req.Message)
	if msg == "" {
		writeErr(w, 400, "消息不能为空")
		return
	}
	agents, err := pg.ListRevEngAgents()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	want := map[string]bool{}
	for _, k := range req.AgentKeys {
		want[strings.TrimSpace(k)] = true
	}
	var targets []*db.RevEngAgent
	for _, a := range agents {
		if !a.Enabled {
			continue
		}
		if len(want) > 0 && !want[a.Key] {
			continue
		}
		if strings.TrimSpace(a.InvokeCommand) == "" {
			continue
		}
		targets = append(targets, a)
	}
	if len(targets) == 0 {
		writeErr(w, 409, "没有可执行的 Agent:请先在下方管理区启用并配置调用命令")
		return
	}

	var fileCtx *db.ReverseSession
	if req.SessionID > 0 {
		if rec, err := pg.GetReverseSession(req.SessionID); err == nil {
			fileCtx = rec
		}
	}

	userRow, err := pg.CreateSquadMessage("user", "", msg, "", "", req.SessionID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}

	if strings.TrimSpace(req.Mode) == "broadcast" {
		created := []*db.SquadMessage{userRow}
		for _, a := range targets {
			row, err := pg.CreateSquadMessage("agent", a.Key, "", "pending", "", req.SessionID)
			if err != nil {
				writeErr(w, 500, err.Error())
				return
			}
			created = append(created, row)
			go s.runSquadMessage(row.ID, a, buildSquadPrompt(a, msg, fileCtx))
		}
		writeJSON(w, 202, map[string]any{"messages": created, "accepted": len(targets)})
		return
	}

	// relay:主指挥优先取 is_primary(即使它没被勾选也要负责决策),否则第一个目标。
	orch := targets[0]
	for _, a := range agents {
		if a.IsPrimary && a.Enabled && strings.TrimSpace(a.InvokeCommand) != "" {
			orch = a
			break
		}
	}
	planRow, err := pg.CreateSquadMessage("agent", orch.Key, "", "pending", "plan", req.SessionID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	go s.runSquadRelay(userRow.ID, orch, targets, msg, fileCtx, req.SessionID, planRow.ID)
	writeJSON(w, 202, map[string]any{"messages": []*db.SquadMessage{userRow, planRow}, "accepted": len(targets)})
}

// pgStopSquad 取消全部执行中的小队任务。
func (s *Server) pgStopSquad(w http.ResponseWriter, r *http.Request) {
	s.squadMu.Lock()
	n := len(s.squadCancels)
	for id, cancel := range s.squadCancels {
		cancel()
		delete(s.squadCancels, id)
	}
	s.squadMu.Unlock()
	writeJSON(w, 200, map[string]any{"stopped": n})
}

// pgRevEngSquadStatus 轻量状态:是否已有小队任务在执行(仪表盘轮询用,避免拉全量消息)。
func (s *Server) pgRevEngSquadStatus(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	n, err := pg.SquadRunningCount()
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"running": n > 0})
}

// ---- 执行器 ----

// runSquadMessage 在后台执行一个 Agent 调用并把结果写回消息行(broadcast 模式)。
func (s *Server) runSquadMessage(msgID int64, a *db.RevEngAgent, prompt string) {
	ctx, cancel := s.squadContext()
	s.squadMu.Lock()
	s.squadCancels[msgID] = cancel
	s.squadMu.Unlock()
	defer func() {
		cancel()
		s.squadMu.Lock()
		delete(s.squadCancels, msgID)
		s.squadMu.Unlock()
	}()
	_, _ = s.runAgentCall(ctx, msgID, a, prompt)
}

// squadContext 派生一个可被「全部停止」取消的后台 context。
func (s *Server) squadContext() (context.Context, context.CancelFunc) {
	if s.ctx != nil {
		return context.WithCancel(s.ctx)
	}
	return context.WithCancel(context.Background())
}

// runAgentCall 执行一个环节:置 running → 执行(流式回写进度)→ done/error。
// 返回清理后的最终输出与错误;鉴权失败也算失败(区分输出文本)。
func (s *Server) runAgentCall(ctx context.Context, msgID int64, a *db.RevEngAgent, prompt string) (string, error) {
	pg := s.m.pg
	if err := pg.UpdateSquadMessage(msgID, "running", "", ""); err != nil {
		log.Printf("[reveng-squad %d] mark running: %v", msgID, err)
	}
	onProgress := func(snap string) {
		if err := pg.UpdateSquadMessageProgress(msgID, clipForDB(snap, squadOutputCap)); err != nil {
			log.Printf("[reveng-squad %d] progress: %v", msgID, err)
		}
	}
	out, _, runErr := s.runCLICommand(ctx, s.squadWorkDir(), a.InvokeCommand, prompt, squadInvokeTimeout, onProgress)
	if runErr != nil {
		errText := runErr.Error()
		if errors.Is(runErr, context.Canceled) {
			errText = "已手动停止"
		}
		_ = pg.UpdateSquadMessage(msgID, "error", clipForDB(out, squadOutputCap), errText)
		return out, runErr
	}
	if cliAuthFailure(out) {
		errText := "该 CLI 尚未登录或鉴权失败,请先在对应工具里完成登录"
		_ = pg.UpdateSquadMessage(msgID, "error", clipForDB(out, squadOutputCap), errText)
		return out, errors.New(errText)
	}
	_ = pg.UpdateSquadMessage(msgID, "done", clipForDB(out, squadOutputCap), "")
	return out, nil
}

// squadMemberResult 记录一位成员在本轮接力中的产出(供后续成员与最终决策引用)。
type squadMemberResult struct {
	Name   string
	Out    string
	Failed bool
}

// runSquadRelay 接力式群聊:主指挥计划 → 成员按顺序执行(人人可见全队进展)→
// 主指挥做最终决策。取消注册在用户消息行 ID 下,「全部停止」一次取消整条流水线。
func (s *Server) runSquadRelay(rootID int64, orch *db.RevEngAgent, targets []*db.RevEngAgent,
	message string, file *db.ReverseSession, sessionID, planRowID int64) {
	pg := s.m.pg
	ctx, cancel := s.squadContext()
	s.squadMu.Lock()
	s.squadCancels[rootID] = cancel
	s.squadMu.Unlock()
	defer func() {
		cancel()
		s.squadMu.Lock()
		delete(s.squadCancels, rootID)
		s.squadMu.Unlock()
	}()

	skills := s.squadSkillsBlock()
	roster := buildSquadRoster(targets, orch)

	// 1) 主指挥出计划(本段输出即群里可见的第一条"思考")。
	planOut, planErr := s.runAgentCall(ctx, planRowID, orch, buildPlanPrompt(orch, message, file, roster, skills))
	if ctx.Err() != nil {
		return
	}
	planNote := planOut
	if planErr != nil {
		planNote = "(计划环节失败: " + planErr.Error() + ")"
	}

	// 2) 成员逐个接力:每个成员的提示词都带主指挥计划 + 前面全部队友产出;
	//    失败不中断流水链,其错误会作为"发生了什么"传给下一位与主指挥。
	var results []squadMemberResult
	for _, w := range targets {
		if w.Key == orch.Key {
			continue
		}
		row, err := pg.CreateSquadMessage("agent", w.Key, "", "pending", "work", sessionID)
		if err != nil {
			log.Printf("[reveng-squad relay] create work row %s: %v", w.Key, err)
			continue
		}
		out, werr := s.runAgentCall(ctx, row.ID, w, buildWorkPrompt(w, message, file, orch.Name, planNote, results, skills))
		if ctx.Err() != nil {
			return
		}
		results = append(results, squadMemberResult{Name: w.Name, Out: out, Failed: werr != nil})
	}

	// 3) 主指挥看完全队产出做最终决策。
	dRow, err := pg.CreateSquadMessage("agent", orch.Key, "", "pending", "decision", sessionID)
	if err != nil {
		log.Printf("[reveng-squad relay] create decision row: %v", err)
		return
	}
	_, _ = s.runAgentCall(ctx, dRow.ID, orch, buildDecisionPrompt(orch, message, file, planNote, results, skills))
}

// buildSquadRoster 生成成员名册(标出主指挥)。
func buildSquadRoster(targets []*db.RevEngAgent, orch *db.RevEngAgent) string {
	parts := make([]string, 0, len(targets))
	for _, a := range targets {
		if a.Key == orch.Key {
			parts = append(parts, a.Name+"(主指挥·你)")
			continue
		}
		parts = append(parts, a.Name)
	}
	return strings.Join(parts, "、")
}

// runCLICommand 按模板执行一条命令。prompt 非空时把模板里的 {prompt} 作为独立
// argv 元素替换;prompt 为空时模板按原样执行(检测命令用)。onProgress 非空时
// 每 1.5s 回调一次当前已产出的输出(流式展示到群里)。
func (s *Server) runCLICommand(ctx context.Context, workDir, tpl, prompt string, timeout time.Duration, onProgress func(string)) (string, int64, error) {
	args, err := splitArgs(tpl)
	if err != nil {
		return "", 0, err
	}
	if len(args) == 0 {
		return "", 0, errors.New("命令模板为空")
	}
	if prompt != "" {
		replaced := false
		for i := range args {
			if args[i] == "{prompt}" {
				args[i] = prompt
				replaced = true
			}
		}
		if !replaced {
			return "", 0, errors.New("调用命令缺少 {prompt} 占位符")
		}
	}

	if workDir != "" {
		_ = os.MkdirAll(workDir, 0o755)
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, args[0], args[1:]...)
	if workDir != "" {
		cmd.Dir = workDir
	}
	cmd.Env = squadChildEnv(userProfileRoot())
	buf := &capBuffer{max: squadOutputCap}
	cmd.Stdout = buf
	cmd.Stderr = buf

	var stopProgress chan struct{}
	if onProgress != nil {
		stopProgress = make(chan struct{})
		go func() {
			ticker := time.NewTicker(1500 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-stopProgress:
					return
				case <-ticker.C:
					if snap := buf.snapshotClean(); snap != "" {
						onProgress(snap)
					}
				}
			}
		}()
	}

	start := time.Now()
	runErr := cmd.Run()
	if stopProgress != nil {
		close(stopProgress)
	}
	latency := time.Since(start).Milliseconds()
	out := cleanCLIOutput(buf.String())
	if buf.truncated && out != "" {
		out += "\n…(输出过长,已截断)"
	}
	if runCtx.Err() == context.DeadlineExceeded {
		return out, latency, fmt.Errorf("执行超时(%s)", timeout)
	}
	if runErr != nil {
		if ctx.Err() == context.Canceled {
			return out, latency, context.Canceled
		}
		if out != "" {
			return out, latency, fmt.Errorf("命令退出异常: %v", runErr)
		}
		return out, latency, runErr
	}
	return out, latency, nil
}

// squadWorkDir 是小队子进程的工作目录(scratch,避免污染仓库)。
func (s *Server) squadWorkDir() string {
	if s.m == nil || s.m.dir == "" {
		return ""
	}
	dir := filepath.Join(s.m.dir, "reveng_squad")
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

// writeSquadFileContext 写入逆向文件上下文块(有挂载文件时)。
func writeSquadFileContext(b *strings.Builder, file *db.ReverseSession) {
	if file == nil {
		return
	}
	fmt.Fprintf(b, "【逆向上下文】你正在协助逆向分析一个二进制文件:\n名称: %s\n大小: %d 字节\nSHA-256: %s\n类型: %s\n本机路径: %s\n需要查看文件内容时用你自己的工具直接读取该路径。\n\n",
		file.FileName, file.FileSize, file.SHA256, file.FileType, file.FilePath)
}

// buildSquadPrompt 拼装 broadcast 模式下发给某个 Agent 的提示词。
func buildSquadPrompt(a *db.RevEngAgent, message string, file *db.ReverseSession) string {
	var b strings.Builder
	writeSquadFileContext(&b, file)
	if a.IsPrimary {
		b.WriteString("你是逆向小队的主指挥(主要 Agent):先拆解任务并给出关键判断,再给出可执行的下一步。\n\n")
	} else {
		b.WriteString("你是逆向小队的执行 Agent:直接给出逆向分析与可执行结论,不要空泛。\n\n")
	}
	b.WriteString("任务: ")
	b.WriteString(message)
	return b.String()
}

// buildPlanPrompt 主指挥的「计划」环节:输出会实时展示给全队,并作为接力依据。
func buildPlanPrompt(orch *db.RevEngAgent, message string, file *db.ReverseSession, roster, skills string) string {
	var b strings.Builder
	b.WriteString(skills)
	writeSquadFileContext(&b, file)
	fmt.Fprintf(&b, "【小队成员】%s\n\n", roster)
	fmt.Fprintf(&b, "你是逆向小队的主指挥(%s)。这是本轮第一环节:先给出计划。你此刻的输出会即时发到小队群里,全体成员都会看到并据此接力执行,请写得具体。\n", orch.Name)
	b.WriteString("请给出:\n1) 关键判断:目标的类型、结构、防护/加壳迹象、最可能的突破口;\n2) 步骤与分工:每位成员负责什么、按什么顺序、各自产出什么;\n3) 风险与证据标准:什么算有效证据,哪些操作有风险要规避。\n要求:命令、路径、工具、偏移、断点写具体,不要空泛的「建议分析」。\n\n")
	fmt.Fprintf(&b, "任务: %s", message)
	return b.String()
}

// buildWorkPrompt 成员「执行」环节:带上主指挥计划与前面全部队友产出。
func buildWorkPrompt(w *db.RevEngAgent, message string, file *db.ReverseSession, orchName, plan string, prev []squadMemberResult, skills string) string {
	var b strings.Builder
	b.WriteString(skills)
	writeSquadFileContext(&b, file)
	fmt.Fprintf(&b, "【主指挥 %s 的计划】\n%s\n\n", orchName, clipForDB(plan, 12000))
	b.WriteString("【已完成的队友进展】\n")
	if len(prev) == 0 {
		b.WriteString("(你是第一个执行的成员,暂无队友产出)\n\n")
	} else {
		for _, p := range prev {
			note := ""
			if p.Failed {
				note = "(执行失败,以下为当时输出)"
			}
			fmt.Fprintf(&b, "- %s %s:\n%s\n\n", p.Name, note, clipForDB(p.Out, 8000))
		}
	}
	fmt.Fprintf(&b, "你是小队的逆向执行 Agent(%s)。基于主指挥的计划与队友进展,完成你负责的部分。\n", w.Name)
	b.WriteString("规则:\n1) 不要重复队友已完成的内容,聚焦增量;\n2) 若发现队友结论有问题,明确指出并给出修正;\n3) 你的输出会发到群里,队友和主指挥都会看到;\n4) 结论必须来自真实观察,给出命令/脚本/偏移/断点/判据等可执行细节。\n\n")
	fmt.Fprintf(&b, "任务: %s", message)
	return b.String()
}

// buildDecisionPrompt 主指挥的「最终决策」环节:看完全队产出后收口。
func buildDecisionPrompt(orch *db.RevEngAgent, message string, file *db.ReverseSession, plan string, results []squadMemberResult, skills string) string {
	var b strings.Builder
	b.WriteString(skills)
	writeSquadFileContext(&b, file)
	fmt.Fprintf(&b, "【你(主指挥 %s)本轮的计划】\n%s\n\n", orch.Name, clipForDB(plan, 12000))
	b.WriteString("【全队产出】\n")
	if len(results) == 0 {
		b.WriteString("(本轮没有成员产出)\n\n")
	} else {
		for _, p := range results {
			note := ""
			if p.Failed {
				note = "(执行失败)"
			}
			fmt.Fprintf(&b, "- %s %s:\n%s\n\n", p.Name, note, clipForDB(p.Out, 8000))
		}
	}
	b.WriteString("你是主指挥,现在做最终决策并收口(你的输出就是本轮群聊的最终结论):\n1) 裁决:采纳/否决各成员的哪些部分,理由是什么;\n2) 当前判断:对目标状态最可靠的结论,标注证据来自哪一步;\n3) 最终行动方案:下一步具体做什么(命令/断点/工具/验证方式),写清执行顺序。\n\n")
	fmt.Fprintf(&b, "任务: %s", message)
	return b.String()
}

// squadSkillsBlock 生成「可用技能」提示:技能库根目录 + 精简清单。技能即本机
// skills 目录下带 SKILL.md 的文件夹,外部 CLI 用自己的文件工具读取后照做。
func (s *Server) squadSkillsBlock() string {
	root := strings.TrimSpace(s.skillDir)
	if root == "" {
		return ""
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return ""
	}
	keywords := []string{"reverse", "pwn", "frida", "ida", "apk", "patch", "crack", "shell", "exploit", "cve", "binary", "malware"}
	type skillEntry struct {
		name  string
		score int
	}
	var list []skillEntry
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		name := e.Name()
		if !fileExists(filepath.Join(root, name, "SKILL.md")) {
			continue
		}
		score := 0
		lower := strings.ToLower(name)
		for _, kw := range keywords {
			if strings.Contains(lower, kw) {
				score++
			}
		}
		list = append(list, skillEntry{name: name, score: score})
	}
	if len(list) == 0 {
		return ""
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].score != list[j].score {
			return list[i].score > list[j].score
		}
		return list[i].name < list[j].name
	})
	limit := len(list)
	if limit > 60 {
		limit = 60
	}
	names := make([]string, 0, limit)
	for _, x := range list[:limit] {
		names = append(names, x.name)
	}
	var b strings.Builder
	b.WriteString("【可用技能(Skill)】本机技能库根目录: ")
	b.WriteString(root)
	b.WriteString("\n每个子目录是一份技能,内含 SKILL.md(用途与逐步用法)。需要时用你的文件读取工具直接打开 <技能库根目录>\\<技能名>\\SKILL.md,按其中方法执行,并在输出里说明用了哪个技能。\n优先相关技能: ")
	b.WriteString(strings.Join(names, "、"))
	if len(list) > limit {
		fmt.Fprintf(&b, "等(共 %d 个,列目录可得全部)", len(list))
	}
	b.WriteString("\n\n")
	return b.String()
}

// ---- 默认命令探测(按本机安装位置) ----

// userProfileRoot 定位「装了这些 CLI 的用户 profile」。
// 服务以 SYSTEM 计划任务运行时 USERPROFILE 指向 systemprofile,直接用它找不到
// 用户目录下的 CLI 与登录态;因此优先 ARTEX_USERPROFILE 显式配置,其次扫描 C:\Users
// 找带 .claude / npm 的 profile。非 SYSTEM 运行时直接用当前用户。
func userProfileRoot() string {
	if v := strings.TrimSpace(os.Getenv("ARTEX_USERPROFILE")); v != "" {
		return v
	}
	if up := os.Getenv("USERPROFILE"); up != "" && !strings.Contains(strings.ToLower(up), "systemprofile") {
		return up
	}
	entries, err := os.ReadDir(`C:\Users`)
	if err != nil {
		return ""
	}
	var candidates []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.EqualFold(name, "public") || strings.EqualFold(name, "default") ||
			strings.EqualFold(name, "default user") || strings.EqualFold(name, "all users") {
			continue
		}
		p := filepath.Join(`C:\Users`, name)
		if pathExists(filepath.Join(p, ".claude")) || pathExists(filepath.Join(p, "AppData", "Roaming", "npm")) {
			candidates = append(candidates, p)
		}
	}
	sort.Strings(candidates)
	if len(candidates) > 0 {
		return candidates[0]
	}
	return ""
}

// squadChildEnv 构造子进程环境:把 profile 相关的变量指向真实用户目录(npm 全局
// bin / node 目录加进 PATH),保证 CLI 能找到自己的配置与登录态;同时压制彩色输出。
func squadChildEnv(profileRoot string) []string {
	overrides := map[string]string{
		"NO_COLOR": "1", "CLICOLOR": "0", "FORCE_COLOR": "0", "TERM": "dumb",
	}
	if profileRoot != "" {
		overrides["USERPROFILE"] = profileRoot
		overrides["HOME"] = profileRoot
		overrides["APPDATA"] = filepath.Join(profileRoot, "AppData", "Roaming")
		overrides["LOCALAPPDATA"] = filepath.Join(profileRoot, "AppData", "Local")
		overrides["USERNAME"] = filepath.Base(profileRoot)
		pathExtra := []string{filepath.Join(profileRoot, "AppData", "Roaming", "npm")}
		if node := findNode(profileRoot); node != "" {
			pathExtra = append(pathExtra, filepath.Dir(node))
		}
		overrides["PATH"] = strings.Join(pathExtra, string(os.PathListSeparator)) +
			string(os.PathListSeparator) + os.Getenv("PATH")
	}
	merged := map[string]string{}
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			merged[k] = v
		}
	}
	for k, v := range overrides {
		merged[k] = v
	}
	out := make([]string, 0, len(merged))
	for k, v := range merged {
		out = append(out, k+"="+v)
	}
	return out
}

// detectCLICommand 返回某 Agent 的默认调用/检测命令模板;未识别返回空。
func detectCLICommand(key string) (invoke, check string) {
	root := userProfileRoot()
	node := findNode(root)
	switch key {
	case "claude-code":
		if p := firstExisting(
			filepath.Join(root, "AppData", "Roaming", "npm", "node_modules", "@anthropic-ai", "claude-code", "bin", "claude.exe"),
			filepath.Join(os.Getenv("APPDATA"), "npm", "node_modules", "@anthropic-ai", "claude-code", "bin", "claude.exe"),
		); p != "" {
			return quoteArg(p) + " -p {prompt}", quoteArg(p) + " --version"
		}
		return "claude -p {prompt}", "claude --version"
	case "codex":
		if p := firstExisting(
			filepath.Join(root, "AppData", "Local", "Programs", "Codex", "app", "resources", "codex.exe"),
			filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Codex", "app", "resources", "codex.exe"),
		); p != "" {
			return quoteArg(p) + " exec --skip-git-repo-check {prompt}", quoteArg(p) + " --version"
		}
		return "codex exec --skip-git-repo-check {prompt}", "codex --version"
	case "cursor":
		if js := cursorAgentJS(root); js != "" {
			nodeExe := node
			if nodeExe == "" {
				nodeExe = firstExisting(filepath.Join(filepath.Dir(js), "node.exe"))
			}
			if nodeExe != "" {
				return quoteArg(nodeExe) + " " + quoteArg(js) + " -p {prompt}",
					quoteArg(nodeExe) + " " + quoteArg(js) + " --version"
			}
		}
		return "cursor-agent -p {prompt}", "cursor-agent --version"
	case "workbuddy":
		js := firstExisting(
			filepath.Join(root, "AppData", "Roaming", "npm", "node_modules", "@tencent-ai", "codebuddy-code", "bin", "codebuddy"),
			filepath.Join(os.Getenv("APPDATA"), "npm", "node_modules", "@tencent-ai", "codebuddy-code", "bin", "codebuddy"),
		)
		if node != "" && js != "" {
			return quoteArg(node) + " " + quoteArg(js) + " -p {prompt}",
				quoteArg(node) + " " + quoteArg(js) + " --version"
		}
		return "codebuddy -p {prompt}", "codebuddy --version"
	}
	return "", ""
}

// findNode 定位 node.exe(PATH 或常见安装位置)。
func findNode(profileRoot string) string {
	if p, err := exec.LookPath("node"); err == nil {
		return p
	}
	for _, c := range []string{
		filepath.Join(os.Getenv("ProgramFiles"), "nodejs", "node.exe"),
		filepath.Join(profileRoot, "AppData", "Roaming", "npm", "node.exe"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "nodejs", "node.exe"),
	} {
		if fileExists(c) {
			return c
		}
	}
	return ""
}

// cursorAgentJS 返回 cursor-agent 最新版本的 index.js 路径。
func cursorAgentJS(profileRoot string) string {
	for _, root := range []string{
		filepath.Join(profileRoot, "AppData", "Local", "cursor-agent", "versions"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "cursor-agent", "versions"),
	} {
		if js := latestCursorJS(root); js != "" {
			return js
		}
	}
	return ""
}

func latestCursorJS(root string) string {
	entries, err := os.ReadDir(root)
	if err != nil {
		return ""
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	if len(names) == 0 {
		return ""
	}
	sort.Strings(names) // 版本号形如 2026.09.02-<commit>,字典序即时间序
	js := filepath.Join(root, names[len(names)-1], "index.js")
	if fileExists(js) {
		return js
	}
	return ""
}

func firstExisting(paths ...string) string {
	for _, p := range paths {
		if p != "" && fileExists(p) {
			return p
		}
	}
	return ""
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// pathExists 判断路径存在(文件或目录都算)。
func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func quoteArg(s string) string { return `"` + s + `"` }

// splitArgs 按 shell 风格切词(支持单双引号,不做转义处理,Windows 路径反斜杠原样保留)。
func splitArgs(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	var quote rune
	started := false
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote = r
			started = true
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if started {
				out = append(out, cur.String())
				cur.Reset()
				started = false
			}
		default:
			cur.WriteRune(r)
			started = true
		}
	}
	if quote != 0 {
		return nil, errors.New("命令模板引号未闭合")
	}
	if started {
		out = append(out, cur.String())
	}
	return out, nil
}

// capBuffer 是限长缓冲:超出部分丢弃并置 truncated(防止 CLI 输出把内存打满)。
// 加锁是因为 stdout/stderr 两条拷贝协程并发写,流式进度协程并发读。
type capBuffer struct {
	mu        sync.Mutex
	b         bytes.Buffer
	max       int
	truncated bool
}

func (c *capBuffer) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.b.Len() >= c.max {
		c.truncated = true
		return len(p), nil
	}
	remain := c.max - c.b.Len()
	if len(p) <= remain {
		return c.b.Write(p)
	}
	n, _ := c.b.Write(p[:remain])
	c.truncated = true
	return n, nil
}

func (c *capBuffer) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.b.String()
}

// snapshotClean 返回当前已产出文本(去 ANSI),流式进度用。
func (c *capBuffer) snapshotClean() string {
	c.mu.Lock()
	s := c.b.String()
	truncated := c.truncated
	c.mu.Unlock()
	out := cleanCLIOutput(s)
	if truncated && out != "" {
		out += "\n…(输出过长,已截断)"
	}
	return out
}

var (
	ansiCSI = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	ansiOSC = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)
	// cliAuthErrRe 识别「CLI 未登录/鉴权失败」的输出。部分 CLI(如 CodeBuddy)鉴权失败
	// 时退出码仍为 0,不能只看 exit code。
	cliAuthErrRe = regexp.MustCompile(`(?i)authentication required|please use /login|please run .{0,24}login|not (logged|signed) in|invalid api key|(api key|token) (is )?(missing|not set|invalid)|unauthorized`)
)

// cliAuthFailure 判断输出是否显示未登录/鉴权失败(按行首部分,避免正文误伤)。
func cliAuthFailure(out string) bool {
	return cliAuthErrRe.MatchString(out)
}

// cleanCLIOutput 去掉 ANSI 控制序列与进度回车,保留可读文本。
func cleanCLIOutput(s string) string {
	s = ansiOSC.ReplaceAllString(s, "")
	s = ansiCSI.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.TrimSpace(s)
}

// clipForDB 截断要落库的输出(按 rune 安全截断,避免切碎 UTF-8)。
func clipForDB(s string, max int) string {
	if len(s) <= max {
		return s
	}
	r := []rune(s)
	if len(r) > max/2 {
		r = r[:max/2]
	}
	return string(r) + "\n…(已截断)"
}

// initRevEngSquad 服务启动时:seed 四个内置 Agent;命令模板为空的行用本机探测值
// 填充;把上次进程遗留的 pending/running 消息标记为中断。
func (s *Server) initRevEngSquad() {
	if s.m == nil || s.m.pg == nil {
		return
	}
	if err := s.m.pg.SeedRevEngAgents(); err != nil {
		log.Printf("[reveng-squad] seed: %v", err)
	}
	agents, err := s.m.pg.ListRevEngAgents()
	if err == nil {
		// 空命令或仍是内置兜底命令(=从没被用户改过)的行,用本机探测值覆盖;
		// 用户手改过的命令保持不动。
		autoFilled := map[string]bool{
			"": true,
			"claude -p {prompt}": true,
			"codex exec --skip-git-repo-check {prompt}": true,
			"cursor-agent -p {prompt}": true,
			"codebuddy -p {prompt}": true,
		}
		for _, a := range agents {
			if !autoFilled[strings.TrimSpace(a.InvokeCommand)] {
				continue
			}
			invoke, check := detectCLICommand(a.Key)
			if invoke == "" {
				continue
			}
			if _, err := s.m.pg.UpdateRevEngAgent(a.Key, db.RevEngAgentPatch{InvokeCommand: &invoke, CheckCommand: &check}); err != nil {
				log.Printf("[reveng-squad] fill defaults %s: %v", a.Key, err)
			}
		}
	}
	if err := s.m.pg.RecoverSquadMessages(); err != nil {
		log.Printf("[reveng-squad] recover: %v", err)
	}
}
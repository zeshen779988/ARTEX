// reveng_squad.go 是「逆向 Agent 小队」的持久层(schema.sql §P)。
// 外部 CLI Agent 的配置(调用模板/探测命令/匹配规则/最近测试结果)与小队群聊流
// (用户消息 + 每个 Agent 的回复状态)都落在这里;执行器在 server/reveng_squad.go。
package db

import (
	"database/sql"
	"errors"
	"time"
)

// RevEngAgent 是一个外部 CLI Agent(Claude Code / Codex / Cursor / WorkBuddy)。
type RevEngAgent struct {
	ID           int64  `json:"id"`
	Key          string `json:"key"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	InvokeCommand string `json:"invoke_command"`
	CheckCommand  string `json:"check_command"`
	ProbePrompt   string `json:"probe_prompt"`
	MatchPattern  string `json:"match_pattern"`
	Enabled       bool   `json:"enabled"`
	IsPrimary     bool   `json:"is_primary"`

	LastCheckAt     *time.Time `json:"last_check_at"`
	LastCheckOK     bool       `json:"last_check_ok"`
	LastCheckOutput string     `json:"last_check_output"`

	LastMatchAt     *time.Time `json:"last_match_at"`
	LastMatchOK     bool       `json:"last_match_ok"`
	LastMatchOutput string     `json:"last_match_output"`

	UpdatedAt time.Time `json:"updated_at"`
}

// SquadMessage 是小队群聊流的一条消息(role=user 为用户输入,agent 为某个 Agent 的回复)。
// Phase 标记接力流程阶段:'' 普通 / plan 主脑计划 / work 成员执行 / decision 最终决策。
type SquadMessage struct {
	ID         int64      `json:"id"`
	Role       string     `json:"role"`
	AgentKey   string     `json:"agent_key"`
	Content    string     `json:"content"`
	Status     string     `json:"status"`
	Output     string     `json:"output"`
	Error      string     `json:"error"`
	Phase      string     `json:"phase"`
	SessionID  int64      `json:"session_id"`
	CreatedAt  time.Time  `json:"created_at"`
	FinishedAt *time.Time `json:"finished_at"`
}

// RevEngAgentPatch 按字段更新(null 不动该列)。
type RevEngAgentPatch struct {
	Name          *string
	Description   *string
	InvokeCommand *string
	CheckCommand  *string
	ProbePrompt   *string
	MatchPattern  *string
	Enabled       *bool
}

const revEngAgentCols = `id, key, name, description, invoke_command, check_command, probe_prompt, match_pattern,
enabled, is_primary, last_check_at, last_check_ok, last_check_output,
last_match_at, last_match_ok, last_match_output, updated_at`

func scanRevEngAgent(row interface{ Scan(...any) error }) (*RevEngAgent, error) {
	a := &RevEngAgent{}
	var lastCheckAt, lastMatchAt sql.NullTime
	err := row.Scan(&a.ID, &a.Key, &a.Name, &a.Description, &a.InvokeCommand, &a.CheckCommand,
		&a.ProbePrompt, &a.MatchPattern, &a.Enabled, &a.IsPrimary,
		&lastCheckAt, &a.LastCheckOK, &a.LastCheckOutput,
		&lastMatchAt, &a.LastMatchOK, &a.LastMatchOutput, &a.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if lastCheckAt.Valid {
		t := lastCheckAt.Time
		a.LastCheckAt = &t
	}
	if lastMatchAt.Valid {
		t := lastMatchAt.Time
		a.LastMatchAt = &t
	}
	return a, err
}

// SeedRevEngAgents 插入四个内置外部 Agent 的骨架行(命令模板由 server 启动时按本机
// 探测填充;已有行不动,保留用户改过的配置)。
func (d *DB) SeedRevEngAgents() error {
	rows := []struct{ key, name, desc, probe, match string }{
		{"claude-code", "Claude Code", "Anthropic 的终端编码 Agent(Claude 模型),擅长逆向推演、脚本编写与多步任务。",
			"你是谁?只回答你的产品名(英文单词,例如:Claude)。", `(?i)claude`},
		{"codex", "Codex", "OpenAI Codex CLI(GPT 系模型),适合代码级分析、批量脚本与快速验证。",
			"Who are you? Reply with only your product name (e.g. Codex or OpenAI).", `(?i)codex|openai|gpt`},
		{"cursor", "Cursor", "Cursor Agent CLI,与编辑器同源的终端 Agent,代码理解与重构见长。",
			"Who are you? Reply with only your product name (e.g. Cursor).", `(?i)cursor`},
		{"workbuddy", "WorkBuddy", "WorkBuddy 桌面端同源的 CodeBuddy CLI(腾讯),办公与代码场景的 AI 助手。",
			"Who are you? Reply with only your product name (e.g. CodeBuddy).", `(?i)codebuddy|workbuddy`},
	}
	for _, r := range rows {
		if _, err := d.Exec(`INSERT INTO reveng_cli_agents(key,name,description,probe_prompt,match_pattern)
VALUES ($1,$2,$3,$4,$5) ON CONFLICT (key) DO NOTHING`, r.key, r.name, r.desc, r.probe, r.match); err != nil {
			return err
		}
	}
	return nil
}

// ListRevEngAgents 返回全部外部 Agent,主要 Agent 排最前。
func (d *DB) ListRevEngAgents() ([]*RevEngAgent, error) {
	rows, err := d.Query(`SELECT ` + revEngAgentCols + ` FROM reveng_cli_agents ORDER BY is_primary DESC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*RevEngAgent{}
	for rows.Next() {
		a, err := scanRevEngAgent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// GetRevEngAgentByKey 按 key 取一个。
func (d *DB) GetRevEngAgentByKey(key string) (*RevEngAgent, error) {
	return scanRevEngAgent(d.QueryRow(`SELECT `+revEngAgentCols+` FROM reveng_cli_agents WHERE key=$1`, key))
}

// UpdateRevEngAgent 按 patch 更新(COALESCE + 显式类型转换,未提供的列保持原值)。
func (d *DB) UpdateRevEngAgent(key string, p RevEngAgentPatch) (*RevEngAgent, error) {
	return scanRevEngAgent(d.QueryRow(`UPDATE reveng_cli_agents SET
name = COALESCE($2::text, name),
description = COALESCE($3::text, description),
invoke_command = COALESCE($4::text, invoke_command),
check_command = COALESCE($5::text, check_command),
probe_prompt = COALESCE($6::text, probe_prompt),
match_pattern = COALESCE($7::text, match_pattern),
enabled = COALESCE($8::boolean, enabled),
updated_at = now()
WHERE key=$1 RETURNING `+revEngAgentCols,
		key, p.Name, p.Description, p.InvokeCommand, p.CheckCommand, p.ProbePrompt, p.MatchPattern, p.Enabled))
}

// SetRevEngPrimary 把某个 Agent 设为主要(独占:其余置 false)。
func (d *DB) SetRevEngPrimary(key string) (*RevEngAgent, error) {
	tx, err := d.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE reveng_cli_agents SET is_primary=false, updated_at=now() WHERE is_primary=true`); err != nil {
		return nil, err
	}
	a, err := scanRevEngAgent(tx.QueryRow(`UPDATE reveng_cli_agents SET is_primary=true, updated_at=now()
WHERE key=$1 RETURNING `+revEngAgentCols, key))
	if err != nil {
		return nil, err
	}
	if a == nil {
		return nil, errors.New("agent 不存在")
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return a, nil
}

// SetRevEngCheckResult 记录一次连通性测试结果。
func (d *DB) SetRevEngCheckResult(key string, ok bool, output string) error {
	_, err := d.Exec(`UPDATE reveng_cli_agents SET last_check_at=now(), last_check_ok=$2, last_check_output=$3 WHERE key=$1`,
		key, ok, output)
	return err
}

// SetRevEngMatchResult 记录一次匹配验证结果。
func (d *DB) SetRevEngMatchResult(key string, ok bool, output string) error {
	_, err := d.Exec(`UPDATE reveng_cli_agents SET last_match_at=now(), last_match_ok=$2, last_match_output=$3 WHERE key=$1`,
		key, ok, output)
	return err
}

// CreateSquadMessage 追加一条小队消息(用户消息或某个 Agent 的回复占位行)。
func (d *DB) CreateSquadMessage(role, agentKey, content, status, phase string, sessionID int64) (*SquadMessage, error) {
	m := &SquadMessage{}
	var finished sql.NullTime
	err := d.QueryRow(`INSERT INTO reveng_squad_messages(role,agent_key,content,status,phase,session_id)
VALUES ($1,$2,$3,$4,$5,$6)
RETURNING id, role, agent_key, content, status, output, error, phase, session_id, created_at, finished_at`,
		role, agentKey, content, status, phase, sessionID).Scan(&m.ID, &m.Role, &m.AgentKey, &m.Content, &m.Status,
		&m.Output, &m.Error, &m.Phase, &m.SessionID, &m.CreatedAt, &finished)
	if err != nil {
		return nil, err
	}
	if finished.Valid {
		t := finished.Time
		m.FinishedAt = &t
	}
	return m, nil
}

// UpdateSquadMessage 更新执行状态;进入终态时写 finished_at。
func (d *DB) UpdateSquadMessage(id int64, status, output, errMsg string) error {
	_, err := d.Exec(`UPDATE reveng_squad_messages SET status=$2, output=$3, error=$4, updated_at=now(),
finished_at = CASE WHEN $2 IN ('done','error') THEN now() ELSE finished_at END
WHERE id=$1`, id, status, output, errMsg)
	return err
}

// UpdateSquadMessageProgress 流式进度:执行中把不断增长的输出写回,页面轮询即为
// 「思考/输出实时发在群里」的效果。只更新仍在 running 的行。
func (d *DB) UpdateSquadMessageProgress(id int64, output string) error {
	_, err := d.Exec(`UPDATE reveng_squad_messages SET output=$2, updated_at=now()
WHERE id=$1 AND status='running' AND finished_at IS NULL`, id, output)
	return err
}

// ListSquadMessages 返回「id > since 或 updated_at >= updatedSince」的消息(升序)。
// 后者让页面能拿到同一行原地变化的执行状态与最终输出;调用方用 id 合并去重。
func (d *DB) ListSquadMessages(since int64, updatedSince time.Time, limit int) ([]*SquadMessage, error) {
	if limit <= 0 || limit > 1000 {
		limit = 500
	}
	if updatedSince.IsZero() {
		updatedSince = time.Unix(0, 0)
	}
	rows, err := d.Query(`SELECT id, role, agent_key, content, status, output, error, phase, session_id, created_at, finished_at
FROM reveng_squad_messages WHERE id > $1 OR updated_at >= $2 ORDER BY id ASC LIMIT $3`, since, updatedSince, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*SquadMessage{}
	for rows.Next() {
		m := &SquadMessage{}
		var finished sql.NullTime
		if err := rows.Scan(&m.ID, &m.Role, &m.AgentKey, &m.Content, &m.Status, &m.Output, &m.Error, &m.Phase,
			&m.SessionID, &m.CreatedAt, &finished); err != nil {
			return nil, err
		}
		if finished.Valid {
			t := finished.Time
			m.FinishedAt = &t
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// SquadRunningCount 返回仍在排队/执行中的消息数(页面据此决定是否继续轮询)。
func (d *DB) SquadRunningCount() (int, error) {
	var n int
	err := d.QueryRow(`SELECT count(*) FROM reveng_squad_messages WHERE status IN ('pending','running')`).Scan(&n)
	return n, err
}

// RecoverSquadMessages 服务重启时把未完成的执行标记为中断,避免永远卡在 running。
func (d *DB) RecoverSquadMessages() error {
	_, err := d.Exec(`UPDATE reveng_squad_messages SET status='error', error='服务重启,任务已中断,请重新发送',
finished_at=now() WHERE status IN ('pending','running')`)
	return err
}
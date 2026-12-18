// cve_assess.go 是「CVE 场景研判」的持久层(schema.sql §N 末尾)。
// 一次研判 = 用户挑中一条公开 CVE + 给出目标站点与诉求,CVE 研判 agent 去核实
// 这个漏洞是否真的适配当前场景。它与 finding_checks 同构,但对象是公开 CVE 而不是
// 已上报漏洞,也不改任何 finding 状态:结论只落在这张表里,供页面上的历史记录展示。
package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// CVEAnalystAgentKey 是内置「CVE 研判」agent 的 key。
const CVEAnalystAgentKey = "cve_analyst"

// 研判结论三选一:适配 / 不适配 / 无法判断。
const (
	CVeVerdictFitting      = "fitting"
	CVeVerdictNotFitting   = "not_fitting"
	CVeVerdictInconclusive = "inconclusive"
)

var ErrCVEOpinionNotRunning = errors.New("本次研判已结束或尚未开始，请重新发起")

func validCVEVerdict(v string) bool {
	switch v {
	case CVeVerdictFitting, CVeVerdictNotFitting, CVeVerdictInconclusive:
		return true
	}
	return false
}

// CVEAssessment 是一次场景研判记录。快照列不入 JSON:它只给 agent 读。
type CVEAssessment struct {
	ID             int64           `json:"id"`
	CveID          string          `json:"cve_id"`
	Target         string          `json:"target"`
	Request        string          `json:"request"`
	ConversationID *int64          `json:"conversation_id"`
	Status         string          `json:"status"`
	Verdict        string          `json:"verdict"`
	Snapshot       json.RawMessage `json:"snapshot,omitempty"`
	Summary        string          `json:"summary"`
	Evidence       string          `json:"evidence"`
	Error          string          `json:"error"`
	CreatedAt      time.Time       `json:"created_at"`
	StartedAt      *time.Time      `json:"started_at"`
	FinishedAt     *time.Time      `json:"finished_at"`
}

const cveAssessCols = `id, cve_id, target, request, conversation_id, status, verdict, summary, evidence, error, created_at, started_at, finished_at`

func scanCVEAssessment(row interface{ Scan(...any) error }) (*CVEAssessment, error) {
	a := &CVEAssessment{}
	err := row.Scan(&a.ID, &a.CveID, &a.Target, &a.Request, &a.ConversationID, &a.Status, &a.Verdict,
		&a.Summary, &a.Evidence, &a.Error, &a.CreatedAt, &a.StartedAt, &a.FinishedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return a, err
}

// CreateCVEAssessment 冻结 CVE 原文与用户诉求,建会话并落第一条消息。
// 同一 (cve_id, target) 已有活跃记录时去重返回(created=false)。
func (d *DB) CreateCVEAssessment(ctx context.Context, cveID, target, request string) (*CVEAssessment, *Conversation, bool, error) {
	cveID = strings.TrimSpace(cveID)
	target = strings.TrimSpace(target)
	request = strings.TrimSpace(request)
	if cveID == "" {
		return nil, nil, false, errors.New("cve_id 不能为空")
	}

	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, false, err
	}
	defer tx.Rollback()

	var snapshot []byte
	err = tx.QueryRowContext(ctx, `
SELECT jsonb_build_object('cve', to_jsonb(c), 'target', $2::text, 'request', $3::text)
FROM cve_entries c WHERE upper(c.cve_id)=upper($1)`, cveID, target, request).Scan(&snapshot)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, false, errors.New("本地 CVE 镜像里没有这条记录，请先在列表中导入")
	}
	if err != nil {
		return nil, nil, false, err
	}

	// 同一 CVE + 同一目标只允许一个活跃研判,避免连点重复派发。
	existing, err := scanCVEAssessment(tx.QueryRowContext(ctx, `SELECT `+cveAssessCols+`
FROM cve_assessments WHERE upper(cve_id)=upper($1) AND target=$2 AND status IN ('pending','running')`, cveID, target))
	if err != nil {
		return nil, nil, false, err
	}
	if existing != nil {
		return existing, nil, false, nil
	}

	title := fmt.Sprintf("CVE 研判 · %s", cveID)
	if runes := []rune(title); len(runes) > 100 {
		title = string(runes[:100])
	}
	conv, err := scanConv(tx.QueryRowContext(ctx, `INSERT INTO conversations(agent_key,title) VALUES ($1,$2) RETURNING `+convCols,
		CVEAnalystAgentKey, title))
	if err != nil {
		return nil, nil, false, err
	}
	a, err := scanCVEAssessment(tx.QueryRowContext(ctx, `INSERT INTO cve_assessments(cve_id,target,request,conversation_id,snapshot)
VALUES ($1,$2,$3,$4,$5) RETURNING `+cveAssessCols, cveID, target, request, conv.ID, snapshot))
	if err != nil {
		return nil, nil, false, err
	}
	msg := a.InitialMessage()
	if _, err = tx.ExecContext(ctx, `INSERT INTO conversation_activities(conversation_id,worker,kind,summary,detail)
VALUES ($1,$2,'user',$3,$4)`, conv.ID, CVEAnalystAgentKey, fmt.Sprintf("研判 %s 是否适配当前场景", cveID), msg); err != nil {
		return nil, nil, false, err
	}
	if err = tx.Commit(); err != nil {
		return nil, nil, false, err
	}
	return a, &conv, true, nil
}

// InitialMessage 是研判会话的第一条用户消息。
func (a *CVEAssessment) InitialMessage() string {
	var b strings.Builder
	fmt.Fprintf(&b, "请研判公开漏洞 %s 是否适配下面这个场景。", a.CveID)
	if a.Target != "" {
		fmt.Fprintf(&b, "\n目标：%s", a.Target)
	}
	if a.Request != "" {
		fmt.Fprintf(&b, "\n诉求：%s", a.Request)
	}
	b.WriteString("\n\n先调用 get_cve_assessment_context 读取本会话关联的 CVE 原文、目标与诉求；" +
		"然后按需对目标做最小化、非破坏性的指纹与版本核实，逐条比对 CVE 的受影响版本区间/前置条件；" +
		"最后调用 record_cve_assessment_result 保存结论（fitting / not_fitting / inconclusive 三选一）。")
	return b.String()
}

// ListCVEAssessments 返回研判历史,可按 cve_id 过滤。
func (d *DB) ListCVEAssessments(cveID string, limit int) ([]*CVEAssessment, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	q := `SELECT ` + cveAssessCols + ` FROM cve_assessments`
	var args []any
	if s := strings.TrimSpace(cveID); s != "" {
		args = append(args, s)
		q += ` WHERE upper(cve_id)=upper($1)`
	}
	args = append(args, limit)
	q += ` ORDER BY id DESC LIMIT $` + fmt.Sprint(len(args))
	rows, err := d.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*CVEAssessment{}
	for rows.Next() {
		a, err := scanCVEAssessment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// GetCVEAssessment 按 id 取一条(含快照)。
func (d *DB) GetCVEAssessment(id int64) (*CVEAssessment, error) {
	a, err := scanCVEAssessment(d.QueryRow(`SELECT `+cveAssessCols+` FROM cve_assessments WHERE id=$1`, id))
	if err != nil || a == nil {
		return a, err
	}
	if err := d.QueryRow(`SELECT snapshot FROM cve_assessments WHERE id=$1`, id).Scan(&a.Snapshot); err != nil {
		return a, err
	}
	return a, nil
}

// CVEAssessmentForConversation 供 agent 工具读取本会话的研判记录 + 快照。
func (d *DB) CVEAssessmentForConversation(ctx context.Context, conversationID int64) (*CVEAssessment, error) {
	a, err := scanCVEAssessment(d.QueryRowContext(ctx, `SELECT `+cveAssessCols+` FROM cve_assessments WHERE conversation_id=$1`, conversationID))
	if err != nil || a == nil {
		return a, err
	}
	if err := d.QueryRowContext(ctx, `SELECT snapshot FROM cve_assessments WHERE id=$1`, a.ID).Scan(&a.Snapshot); err != nil {
		return a, err
	}
	return a, nil
}

// FailPendingCVEAssessmentForConversation 在 run 起不来时封口,避免行永远停在 pending
// 把活跃占用索引占死。
func (d *DB) FailPendingCVEAssessmentForConversation(conversationID int64, reason string) error {
	_, err := d.Exec(`UPDATE cve_assessments SET status='failed', error=$2, finished_at=now()
WHERE conversation_id=$1 AND status IN ('pending','running')`, conversationID, reason)
	return err
}

func (d *DB) StartCVEAssessment(ctx context.Context, id int64) (bool, error) {
	res, err := d.ExecContext(ctx, `UPDATE cve_assessments SET status='running', started_at=now() WHERE id=$1 AND status='pending'`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// RecordCVEAssessmentResult 写入结论。归属来自运行期会话上下文,工具参数无法篡改。
func (d *DB) RecordCVEAssessmentResult(ctx context.Context, conversationID int64, verdict, summary, evidence string) error {
	if !validCVEVerdict(verdict) {
		return errors.New("verdict 必须为 fitting / not_fitting / inconclusive")
	}
	summary, evidence = strings.TrimSpace(summary), strings.TrimSpace(evidence)
	if summary == "" || evidence == "" {
		return errors.New("summary 与 evidence 不能为空；无法判断时说明已核实的内容与阻塞原因")
	}
	if len(summary) > 16000 || len(evidence) > 128000 {
		return errors.New("研判结论过长（summary ≤ 16KB，evidence ≤ 128KB）")
	}
	res, err := d.ExecContext(ctx, `UPDATE cve_assessments SET verdict=$2,summary=$3,evidence=$4
WHERE conversation_id=$1 AND status='running' AND (verdict='' OR (verdict=$2 AND summary=$3 AND evidence=$4))`, conversationID, verdict, summary, evidence)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrCVEOpinionNotRunning
	}
	return nil
}

// FinishCVEAssessment 封口。没有结论就按 failed 记,不伪造结果。
func (d *DB) FinishCVEAssessment(id int64, status, reason string) error {
	if status != "completed" && status != "failed" && status != "stopped" {
		return errors.New("invalid terminal assessment status")
	}
	_, err := d.Exec(`UPDATE cve_assessments SET
status=CASE WHEN $2='completed' AND verdict='' THEN 'failed' ELSE $2 END,
error=CASE WHEN $2='completed' AND verdict='' THEN 'Agent 未保存研判结论，请查看会话' ELSE $3 END,
finished_at=now() WHERE id=$1 AND status IN ('pending','running')`, id, status, reason)
	return err
}

// RecoverCVEAssessments 在服务重启时把未完成的研判标记为中断。
func (d *DB) RecoverCVEAssessments() error {
	_, err := d.Exec(`UPDATE cve_assessments SET status='stopped', error='服务重启，研判已中断，请重新发起', finished_at=now()
WHERE status IN ('pending','running')`)
	return err
}

// reverse.go 是「逆向管理」的持久层(schema.sql §O)。
// 一次逆向 = 用户上传的一个二进制文件 + 可选的专属分析会话(reverse_analyst)。
// 文件本体在磁盘上,这里只记元数据与会话绑定;分析过程就是普通 conversation,
// 步骤落 conversation_activities,页面轮询渲染。
package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ReverseAnalystAgentKey 是内置「逆向分析」agent 的 key。
const ReverseAnalystAgentKey = "reverse_analyst"

// ReverseSession 是一次二进制上传记录。FilePath 是服务器本地路径,不下发前端。
type ReverseSession struct {
	ID             int64     `json:"id"`
	FileName       string    `json:"file_name"`
	FileSize       int64     `json:"file_size"`
	SHA256         string    `json:"sha256"`
	FileType       string    `json:"file_type"`
	FilePath       string    `json:"-"`
	ConversationID *int64    `json:"conversation_id"`
	CreatedAt      time.Time `json:"created_at"`
}

const reverseSessionCols = `id, file_name, file_size, sha256, file_type, file_path, conversation_id, created_at`

func scanReverseSession(row interface{ Scan(...any) error }) (*ReverseSession, error) {
	s := &ReverseSession{}
	err := row.Scan(&s.ID, &s.FileName, &s.FileSize, &s.SHA256, &s.FileType, &s.FilePath, &s.ConversationID, &s.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return s, err
}

// CreateReverseSession 登记一次上传(文件已落盘)。
func (d *DB) CreateReverseSession(fileName string, size int64, sha256, fileType, filePath string) (*ReverseSession, error) {
	return scanReverseSession(d.QueryRow(`INSERT INTO reverse_sessions(file_name,file_size,sha256,file_type,file_path)
VALUES ($1,$2,$3,$4,$5) RETURNING `+reverseSessionCols, fileName, size, sha256, fileType, filePath))
}

// ListReverseSessions 返回最近的上传记录,页面右侧历史列表用它。
func (d *DB) ListReverseSessions(limit int) ([]*ReverseSession, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := d.Query(`SELECT `+reverseSessionCols+` FROM reverse_sessions ORDER BY id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*ReverseSession{}
	for rows.Next() {
		s, err := scanReverseSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// GetReverseSession 按 id 取一条。
func (d *DB) GetReverseSession(id int64) (*ReverseSession, error) {
	return scanReverseSession(d.QueryRow(`SELECT `+reverseSessionCols+` FROM reverse_sessions WHERE id=$1`, id))
}

// DeleteReverseSession 删除一条记录(文件清理由调用方负责)。
func (d *DB) DeleteReverseSession(id int64) (int64, error) {
	res, err := d.Exec(`DELETE FROM reverse_sessions WHERE id=$1`, id)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ReverseSessionForConversation 供 agent 工具读取本会话绑定的上传记录。
func (d *DB) ReverseSessionForConversation(ctx context.Context, conversationID int64) (*ReverseSession, error) {
	return scanReverseSession(d.QueryRowContext(ctx, `SELECT `+reverseSessionCols+` FROM reverse_sessions WHERE conversation_id=$1`, conversationID))
}

// EnsureReverseConversation 返回该上传文件绑定的分析会话;没有就新建(绑定
// reverse_analyst 并把首条用户消息落进 transcript)。created 表示本次新建。
func (d *DB) EnsureReverseConversation(ctx context.Context, id int64) (*ReverseSession, *Conversation, bool, error) {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, false, err
	}
	defer tx.Rollback()

	sess, err := scanReverseSession(tx.QueryRowContext(ctx,
		`SELECT `+reverseSessionCols+` FROM reverse_sessions WHERE id=$1 FOR UPDATE`, id))
	if err != nil {
		return nil, nil, false, err
	}
	if sess == nil {
		return nil, nil, false, errors.New("逆向记录不存在，请先上传文件")
	}
	if sess.ConversationID != nil {
		conv, err := scanConv(tx.QueryRowContext(ctx, `SELECT `+convCols+` FROM conversations WHERE id=$1`, *sess.ConversationID))
		if err == nil {
			return sess, &conv, false, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, nil, false, err
		}
		// 会话已被用户删除:清掉悬空引用,重新建一个。
		if _, err := tx.ExecContext(ctx, `UPDATE reverse_sessions SET conversation_id=NULL WHERE id=$1`, id); err != nil {
			return nil, nil, false, err
		}
	}

	title := fmt.Sprintf("逆向 · %s", sess.FileName)
	if runes := []rune(title); len(runes) > 100 {
		title = string(runes[:100])
	}
	conv, err := scanConv(tx.QueryRowContext(ctx, `INSERT INTO conversations(agent_key,title) VALUES ($1,$2) RETURNING `+convCols,
		ReverseAnalystAgentKey, title))
	if err != nil {
		return nil, nil, false, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE reverse_sessions SET conversation_id=$2 WHERE id=$1`, id, conv.ID); err != nil {
		return nil, nil, false, err
	}
	sess.ConversationID = &conv.ID
	msg := sess.InitialMessage()
	if _, err := tx.ExecContext(ctx, `INSERT INTO conversation_activities(conversation_id,worker,kind,summary,detail)
VALUES ($1,$2,'user',$3,$4)`, conv.ID, ReverseAnalystAgentKey, "对上传文件开始初步逆向分析", msg); err != nil {
		return nil, nil, false, err
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, false, err
	}
	return sess, &conv, true, nil
}

// InitialMessage 是分析会话的第一条用户消息(文件元数据 + 分析要求)。
func (s *ReverseSession) InitialMessage() string {
	var b strings.Builder
	b.WriteString("我上传了一个二进制文件，请开始逆向分析。")
	fmt.Fprintf(&b, "\n文件名：%s\n文件大小：%s", s.FileName, humanFileSize(s.FileSize))
	if s.SHA256 != "" {
		fmt.Fprintf(&b, "\nSHA-256：%s", s.SHA256)
	}
	if s.FileType != "" {
		fmt.Fprintf(&b, "\n初步识别：%s", s.FileType)
	}
	b.WriteString("\n\n先调用 get_reverse_file_info 读取文件信息与开头十六进制，概述文件类型/架构/入口点/节区/是否加壳迹象；" +
		"再按需用 read_reverse_hex、parse_binary_headers、extract_reverse_strings、search_reverse_pattern 深入。回答完毕等待我继续提问。")
	return b.String()
}

// humanFileSize 渲染人类可读大小(与 server 层 humanBytes 同规则,db 层自持一份)。
func humanFileSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}
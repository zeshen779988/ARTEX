// attempts.go implements the payload/technique attempt ledger. It is the
// negative memory that survives transcript compaction: what was tried on an
// asset, with which payload class, and whether it worked, produced a gradient,
// or was a dead end. Workers read it before acting; the stuck detector and the
// coverage matrix can consume it later.
package db

import (
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Attempt is one recorded technique/payload attempt.
type Attempt struct {
	ID           int64     `json:"id"`
	TaskID       int64     `json:"task_id"`
	AssetID      int64     `json:"asset_id,omitempty"`
	IntentID     int64     `json:"intent_id,omitempty"`
	Worker       string    `json:"worker,omitempty"`
	Technique    string    `json:"technique"`
	PayloadClass string    `json:"payload_class,omitempty"`
	Outcome      string    `json:"outcome"` // worked | dead | gradient | unknown
	Signal       string    `json:"signal,omitempty"`
	Target       string    `json:"target,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// RecordAttemptReq is the write input. Technique is required; everything else is
// best-effort metadata. Outcome is normalized to worked|dead|gradient|unknown.
type RecordAttemptReq struct {
	TaskID       int64
	AssetID      int64
	IntentID     int64
	Worker       string
	Technique    string
	PayloadClass string
	Outcome      string
	Signal       string
	Target       string
}

func truncateAttempt(s string, n int) string {
	s = strings.TrimSpace(s)
	if n <= 0 || len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "")
}

// RecordAttempt appends one ledger row. It never blocks on company-scope locks:
// attempts are task-local telemetry, not asset mutations.
func (s *AssetStore) RecordAttempt(req RecordAttemptReq) (int64, error) {
	technique := truncateAttempt(req.Technique, 200)
	if technique == "" {
		return 0, fmt.Errorf("technique is required")
	}
	outcome := strings.ToLower(strings.TrimSpace(req.Outcome))
	switch outcome {
	case "worked", "dead", "gradient":
	default:
		outcome = "unknown"
	}
	var assetID, intentID any
	if req.AssetID > 0 {
		assetID = req.AssetID
	}
	if req.IntentID > 0 {
		intentID = req.IntentID
	}
	q := `INSERT INTO attempts(task_id, asset_id, intent_id, worker, technique, payload_class, outcome, signal, target)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`
	args := []any{
		req.TaskID, assetID, intentID, truncateAttempt(req.Worker, 80),
		technique, truncateAttempt(req.PayloadClass, 120), outcome,
		truncateAttempt(req.Signal, 500), truncateAttempt(req.Target, 500),
	}
	var id int64
	var err error
	if s.tx != nil {
		err = s.tx.QueryRow(q, args...).Scan(&id)
	} else {
		err = s.db.QueryRow(q, args...).Scan(&id)
	}
	return id, err
}

// RecentAttemptsForAssets returns the latest attempts touching any of assetIDs
// in a task. Empty assetIDs falls back to the task-wide ledger. limit is capped
// at 50 so a worker's prompt cannot be flooded.
func (s *AssetStore) RecentAttemptsForAssets(taskID int64, assetIDs []int64, limit int) ([]Attempt, error) {
	if taskID <= 0 {
		return nil, nil
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	q := `SELECT id, task_id, COALESCE(asset_id,0), COALESCE(intent_id,0), worker,
       technique, payload_class, outcome, signal, target, created_at
FROM attempts WHERE task_id=$1`
	args := []any{taskID}
	if len(assetIDs) > 0 {
		q += ` AND asset_id = ANY($2::bigint[])`
		args = append(args, int64ArrayLiteral(assetIDs))
	}
	q += ` ORDER BY created_at DESC, id DESC LIMIT ` + strconv.Itoa(limit)

	var rows *sql.Rows
	var err error
	if s.tx != nil {
		rows, err = s.tx.Query(q, args...)
	} else {
		rows, err = s.db.Query(q, args...)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Attempt, 0, limit)
	for rows.Next() {
		var a Attempt
		if err := rows.Scan(&a.ID, &a.TaskID, &a.AssetID, &a.IntentID, &a.Worker,
			&a.Technique, &a.PayloadClass, &a.Outcome, &a.Signal, &a.Target, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// int64ArrayLiteral renders ids as a Postgres bigint[] literal ("{1,2,3}").
// Passing a string avoids driver-specific array encodings.
func int64ArrayLiteral(ids []int64) string {
	var b strings.Builder
	b.WriteByte('{')
	for i, id := range ids {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatInt(id, 10))
	}
	b.WriteByte('}')
	return b.String()
}

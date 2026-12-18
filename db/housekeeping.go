package db

import "time"

// housekeeping.go —— 数据保留治理的 DB 侧操作。由 server 的每日 housekeeping
// 循环驱动（参照 llm_records 的保留模式）。

// PruneServerLogsBefore deletes server_logs rows older than cutoff.
func (d *DB) PruneServerLogsBefore(cutoff time.Time) (int64, error) {
	res, err := d.Exec(`DELETE FROM server_logs WHERE created_at < $1`, cutoff)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// ClearTerminalSideQuestionSnapshots blanks the conversation snapshots of side
// questions attached to terminal tasks. These snapshots are the single largest
// object in the database (tens of MB of TOAST) and can never be resumed once the
// task is done/failed/timeout. Session rows and their keys are kept so idempotent
// re-inserts and FK references from side_question_requests still hold.
func (d *DB) ClearTerminalSideQuestionSnapshots() (int64, error) {
	res, err := d.Exec(`
UPDATE side_question_sessions s
SET snapshot = '{}'::jsonb, memory = '{}'::jsonb
FROM tasks t
WHERE s.task_id = t.id
  AND t.status IN ('done','failed','timeout')
  AND (s.snapshot <> '{}'::jsonb OR s.memory <> '{}'::jsonb)`)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}
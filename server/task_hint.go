// task_hint.go exposes the human steering channel directly over HTTP.
//
// add_task_hint used to exist only as an orchestration-agent tool: the operator
// had to ask mainagent to relay a hint, and POSTMORTEM R2 showed that relay
// failing while a decisive intent starved. This endpoint lets the UI write the
// hint straight into the task's exploration graph and wake its planner.
package server

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/db"
)

func (s *Server) postTaskHint(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeErr(w, 400, "missing task id")
		return
	}
	if _, ok := s.m.Task(id); !ok {
		writeErr(w, 404, "task not found")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
	var body struct {
		Text        string         `json:"text"`
		Hints       []any          `json:"hints"`
		AssetIDs    []int64        `json:"asset_ids"`
		TrafficRefs []db.TrafficRef `json:"traffic_refs"`
	}
	if err := decode(r, &body); err != nil {
		writeErr(w, 400, "invalid JSON: "+err.Error())
		return
	}
	payload := map[string]any{"task_id": id}
	if len(body.Hints) > 0 {
		payload["hints"] = body.Hints
	} else {
		if strings.TrimSpace(body.Text) == "" {
			writeErr(w, 400, "提示内容不能为空")
			return
		}
		payload["text"] = body.Text
		if len(body.AssetIDs) > 0 {
			payload["asset_ids"] = body.AssetIDs
		}
		if len(body.TrafficRefs) > 0 {
			payload["traffic_refs"] = body.TrafficRefs
		}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	res, err := s.delegateToTask(r.Context(), raw, (*agent.ToolSet).AddHintTool)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if res.IsError {
		writeErr(w, 400, res.Flatten())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "result": res.Flatten()})
}
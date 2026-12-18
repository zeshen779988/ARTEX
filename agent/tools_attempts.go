package agent

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/Autumn-27/artex/db"
	actool "github.com/Autumn-27/norma/tool"
)

// recordAttempt is the worker's attempt-ledger writer. Payload-level dead ends
// normally die with the transcript (cold compaction folds them away); this tool
// persists them so the next intent on the same asset does not re-throw the same
// sqlmap/ffuf/payload class. outcome must be one of worked|dead|gradient.
func (t *ToolSet) recordAttempt() actool.CoreTool {
	return writeTool(
		"record_attempt",
		"把一次技术/payload 尝试写入任务尝试台账（跨意图保留）：技术名、payload 类别、结果(worked/dead/gradient)、判定信号、目标。\n"+
			"规则：每完成一种技术尝试就记一条，无论成功还是失败；同一目标已标记 dead 的尝试不要原样重复。"+
			"asset_id 省略时默认挂到本意图第一个目标资产。",
		obj(map[string]any{
			"technique":     str("技术/工具/手法，例如 sqlmap-boolean、union-select、JWT-none、SMB-PTH、file-upload-bypass"),
			"payload_class": str("payload 类别，例如 boolean-blind / time-blind / union / xxe / oob / auth-bypass（可空）"),
			"outcome": map[string]any{
				"type":        "string",
				"enum":        []string{"worked", "dead", "gradient", "unknown"},
				"description": "worked=成功触发；dead=确认此路不通；gradient=有细微差异但未成功；unknown=暂不确定",
			},
			"signal":   str("判定依据（一行）：关键响应/报错/回连命中/差异特征"),
			"target":   str("目标 URL / 主机:端口 / 接口（可选；默认取意图第一个资产）"),
			"asset_id": idp("资产 id（可选；默认取本意图第一个目标资产）"),
		}),
		func(_ context.Context, in json.RawMessage) (actool.Result, error) {
			if t.as == nil {
				return actool.Errorf("尝试台账不可用：数据库未装配。"), nil
			}
			var a struct {
				Technique    string `json:"technique"`
				PayloadClass string `json:"payload_class"`
				Outcome      string `json:"outcome"`
				Signal       string `json:"signal"`
				Target       string `json:"target"`
				AssetID      int64  `json:"asset_id"`
			}
			_ = json.Unmarshal(in, &a)
			if a.Technique == "" {
				return actool.Errorf("technique 为必填参数"), nil
			}
			assetID := a.AssetID
			if assetID <= 0 && len(t.intentAssets) > 0 {
				assetID = t.intentAssets[0]
			}
			target := a.Target
			if target == "" && assetID > 0 {
				if assets, err := t.as.GetByIDs([]int64{assetID}); err == nil && len(assets) > 0 {
					target = firstNonEmptyAttemptTarget(assets[0])
				}
			}
			id, err := t.as.RecordAttempt(db.RecordAttemptReq{
				TaskID: t.taskID, AssetID: assetID, IntentID: t.ownerNode, Worker: t.worker,
				Technique: a.Technique, PayloadClass: a.PayloadClass,
				Outcome: a.Outcome, Signal: a.Signal, Target: target,
			})
			if err != nil {
				return actool.Errorf(fmt.Sprintf("写入尝试台账失败: %v", err)), nil
			}
			return jsonResult(map[string]any{"id": id, "outcome": a.Outcome, "asset_id": assetID})
		},
	)
}

func firstNonEmptyAttemptTarget(a *db.Asset) string {
	if a == nil {
		return ""
	}
	for _, v := range []string{a.URL, a.Domain, a.IP} {
		if v != "" {
			return v
		}
	}
	return ""
}

func clipAttemptSignal(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

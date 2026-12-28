package essencefilter

import (
	"fmt"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reserve"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reservelog"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/i18n"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/maafocus"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
)

// 只有实际运行时的适配层依赖 Pipeline 节点名。
// 本页队列耗尽时必须明确跳转到 SwipeNext，即使最后一格已跳过。
var reserveDestinations = map[string]string{
	reserve.PrepareGroup:         "EssenceReserveOpenFilter",
	reserve.CloseEmptyFilter:     "EssenceReserveCloseEmptyFilter",
	reserve.NextEmptyCombination: "EssenceReserveNextEmptyCombination",
	reserve.StartScan:            "EssenceReserveReadCount",
	reserve.Advance:              "EssenceReserveGridAdvance",
	reserve.OpenDetail:           "EssenceReserveGridClickPending",
	reserve.Swipe:                "EssenceReserveGridSwipeNext",
	reserve.StageEnd:             "EssenceReserveStageEnd",
	reserve.EnsureLocked:         "EssenceReserveClickLock",
	reserve.EnsureDiscarded:      "EssenceReserveClickDiscard",
	reserve.ReturnTop:            "EssenceReserveReturnToTop",
	reserve.SwipeBack:            "EssenceReserveSwipeBack",
	reserve.NextCombination:      "EssenceReserveNextCombination",
}

// reserveRoute 指定本次决策的动态出口。筛选结果非空时要先点击保存，
// 标记操作后则要等缩略图检查结束再分发下一步。
func reserveRoute(node, kind, intent string) (source, target string, err error) {
	target, ok := reserveDestinations[intent]
	if !ok {
		return "", "", fmt.Errorf("unsupported reserve intent %q", intent)
	}
	if kind == reserve.MarkConfirmed {
		// 只改缩略图检查之后的出口。若直接改确认节点的 next，就会跳过 AwaitThumb，
		// 下一次网格识别可能在缩略图更新前覆盖 C++ 保存的待处理格子。
		return "EssenceReserveRescan", target, nil
	}
	if kind == reserve.Count && intent == reserve.StartScan {
		return node, "EssenceReserveSaveFilter", nil
	}
	return node, target, nil
}

func routeReserve(ctx *maa.Context, node, kind string, d reserve.Decision, st *RunState) error {
	s := st.Reserve
	switch d.Intent {
	case reserve.Finish:
		return finishReserve(ctx, node, st)
	case reserve.PrepareGroup, reserve.Continue:
		if d.Intent == reserve.PrepareGroup {
			st.reportReserveProgress(ctx)
		}
		nodes, err := reserveFilterOverride(s, st.filterLabels)
		if err != nil {
			return err
		}
		if err := ctx.OverridePipeline(nodes); err != nil {
			return err
		}
		// 空组和槽位确认都留在弹窗内，沿用刚设置的 next。
		// 只有从非空组的列表页进入下一组时，才需要在这里重新路由到打开筛选弹窗的节点。
		if node != "EssenceReserveNextCombination" {
			return nil
		}
	case reserve.OpenDetail:
		st.clearReserveDetail()
	}
	source, target, err := reserveRoute(node, kind, d.Intent)
	if err != nil {
		return err
	}
	if kind == reserve.BeginScan || d.Revisit != nil {
		if err := ctx.OverridePipeline(reserveScanOverride(s, d.Revisit)); err != nil {
			return err
		}
	}
	switch kind {
	case reserve.BeginScan:
		maafocus.Print(ctx, i18n.T("essencefilter.reserve.stage", i18n.T("essencefilter.reserve.phase."+s.Phase), s.Combination+1))
	case reserve.MarkConfirmed:
		// 等待缩略图更新期间，C++ 仍需保留上一轮的待处理格子。
		// 直到后续 BeginScan 才下发新的扫描轮次。
		if err := ctx.OverridePipeline(map[string]any{
			"EssenceReserveThumbUpdated": reserveRecognition("EssenceGridPendingThumbRecognition", map[string]any{"thumb_state": d.Thumb}),
		}); err != nil {
			return err
		}
	}
	return ctx.OverrideNext(source, []maa.NextItem{{Name: target}})
}

// 仅去重任务提高共用 OCR 节点的阈值。第三槽等级的裁剪范围不同，在 Pipeline 中保留独立的识别定义。
func reserveDetailOverride() map[string]any {
	nodes := make(map[string]any)
	for _, suffix := range []string{"1", "1Level", "2", "2Level", "3"} {
		nodes["EssenceFilterCheckItemSlot"+suffix] = map[string]any{
			"recognition": map[string]any{"param": map[string]any{"threshold": 0.5}},
		}
	}
	return nodes
}

func reserveRecognition(name string, params map[string]any) map[string]any {
	return map[string]any{
		"recognition": map[string]any{"type": "Custom", "param": map[string]any{
			"custom_recognition": name, "custom_recognition_param": params,
		}},
	}
}

// 每次重新扫描都要重置目标，包括缩略图变化触发的重扫。
// 此处只更新下一次识别的参数。实际调用 EssenceReserveGridAdvance 前，仍可用当前格子核对缩略图。
func reserveScanOverride(s *reserve.State, pos *reserve.Position) map[string]any {
	// 普通扫描也要显式传入空的 revisit，省略该字段可能沿用上一次回访的坐标。
	var target any
	if pos != nil {
		target = map[string]any{"row": pos.Row, "col": pos.Col, "scan_epoch": s.Epoch}
	}
	grid := reserveRecognition("EssenceReserveGridAdvanceRecognition", map[string]any{"revisit": target})
	grid["attach"] = map[string]any{"scan_epoch": s.Epoch, "group_size": s.Total}
	return map[string]any{"EssenceReserveGridAdvance": grid}
}

func finishReserve(ctx *maa.Context, node string, st *RunState) error {
	s := st.Reserve
	if !s.Complete || s.CompletedGroups != s.TotalGroups() {
		return fmt.Errorf("only %d of %d reserve groups completed", s.CompletedGroups, s.TotalGroups())
	}
	if err := ctx.OverrideNext(node, []maa.NextItem{}); err != nil {
		return err
	}
	st.reportReserveProgress(ctx)
	st.trace.end(reservelog.Success, node, "", s)
	maafocus.Print(ctx, i18n.T("essencefilter.reserve.summary", s.CoveredGroups, s.TotalGroups()-s.CoveredGroups,
		s.Stats.AddedLocks, s.Stats.RemovedLocks, s.Stats.ClearedDiscards, s.Stats.AddedDiscards))
	currentRun = nil
	return nil
}

package essencefilter

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/matchapi"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reserve"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/i18n"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/maafocus"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/recogtarget"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

// EssenceReserveInitAction 初始化去重任务的独立保留计划和共用网格节点。
type EssenceReserveInitAction struct{}

// EssenceReserveStepAction 转发已通过校验的节点提供的观测事件。
type EssenceReserveStepAction struct{}

// EssenceReserveCountAction 读取筛选弹窗中 OCR 识别出的数量。
type EssenceReserveCountAction struct{}

// EssenceReserveAdvanceAction 在 Pipeline 打开详情前记录 C++ 选中的格子。
type EssenceReserveAdvanceAction struct{}

// EssenceReserveDecisionAction 将归一化后的词条、等级及详情标记提交给决策层。
type EssenceReserveDecisionAction struct{}

// EssenceReserveThumbResultAction 记录等待缩略图更新的结果。
type EssenceReserveThumbResultAction struct{}

// EssenceReserveFailAction 报告去重任务失败或状态不一致，并停止后续操作。
type EssenceReserveFailAction struct{}

var (
	_ maa.CustomActionRunner = &EssenceReserveThumbResultAction{}
	_ maa.CustomActionRunner = &EssenceReserveInitAction{}
	_ maa.CustomActionRunner = &EssenceReserveStepAction{}
	_ maa.CustomActionRunner = &EssenceReserveCountAction{}
	_ maa.CustomActionRunner = &EssenceReserveAdvanceAction{}
	_ maa.CustomActionRunner = &EssenceReserveDecisionAction{}
	_ maa.CustomActionRunner = &EssenceReserveFailAction{}
)

func (a *EssenceReserveInitAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	st := startReserve(arg.TaskID, arg.CurrentTaskName)
	opts, err := getOptionsFromAttach(ctx, arg.CurrentTaskName)
	if err != nil {
		return reserveFailure(ctx, arg, fmt.Errorf("load options from %s: %w", arg.CurrentTaskName, err))
	}
	engine, err := loadMatchEngine(opts)
	if err != nil {
		return reserveFailure(ctx, arg, err)
	}
	pools, err := reservePoolIDs(engine.SkillPools())
	if err != nil {
		return reserveFailure(ctx, arg, err)
	}
	start, err := parseReserveStartGroup(opts.ReserveStartGroup, len(pools[0])*len(pools[1])*len(pools[2]))
	if err != nil {
		return reserveFailure(ctx, arg, err)
	}
	keepCount, err := parseReserveKeepCount(opts.ReserveKeepCount)
	if err != nil {
		return reserveFailure(ctx, arg, err)
	}
	state, err := reserve.NewWithCount(pools, start, keepCount)
	if err != nil {
		return reserveFailure(ctx, arg, err)
	}
	st.filterLabels, err = loadReserveFilterLabels("locales/interface/zh_cn.json", pools)
	if err != nil {
		return reserveFailure(ctx, arg, err)
	}
	if err := ctx.OverridePipeline(reserveDetailOverride()); err != nil {
		return reserveFailure(ctx, arg, fmt.Errorf("set reserve detail OCR threshold: %w", err))
	}
	st.MatchEngine, st.PipelineOpts, st.Reserve = engine, *opts, state
	st.trace.entry(log.Info(), arg.CurrentTaskName, "ready").Int("start_group", start).
		Int("total_groups", state.TotalGroups()).Int("keep_count", keepCount).
		Str("rule_version", reserve.RuleVersion).Str("data_version", engine.DataVersion()).Msg("reserve initialized")
	if state.StartGroup == 1 {
		maafocus.Print(ctx, i18n.T("essencefilter.reserve.started", state.TotalGroups(), state.KeepCount))
	} else {
		maafocus.Print(ctx, i18n.T("essencefilter.reserve.started_from", state.StartGroup, state.TotalGroups(), state.KeepCount))
	}
	return true
}

func parseReserveStartGroup(raw string, total int) (int, error) {
	return parseReserveInput(raw, total, "option.EssenceReserveStartGroup.input.error")
}

func parseReserveKeepCount(raw string) (int, error) {
	// 32 位和 64 位平台都沿用任务配置中最多九位有效数字的限制。
	return parseReserveInput(raw, 999_999_999, "option.EssenceReserveKeepCount.input.error")
}

func parseReserveInput(raw string, maximum int, errorKey string) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 1, nil
	}
	value, err := strconv.ParseUint(raw, 10, 31)
	if err != nil || value == 0 || int(value) > maximum {
		return 0, errors.New(i18n.T(errorKey))
	}
	return int(value), nil
}

// 只有这些节点对应固定事件。共用筛选确认节点从识别结果中读取槽位。
var reserveSteps = map[string]reserve.Event{
	"EssenceReserveNextCombination":      {Kind: reserve.NextGroup},
	"EssenceReserveNextEmptyCombination": {Kind: reserve.NextGroup},
	"EssenceReserveReadCount":            {Kind: reserve.BeginScan},
	"EssenceReserveAtTop":                {Kind: reserve.BeginScan, AtTop: true},
	"EssenceReserveBelowTop":             {Kind: reserve.BelowTop},
	"EssenceReserveStageEnd":             {Kind: reserve.ScanEnd},
	"EssenceReserveConfirmLocked":        {Kind: reserve.MarkConfirmed, Confirmation: "lock"},
	"EssenceReserveConfirmDiscarded":     {Kind: reserve.MarkConfirmed, Confirmation: "discard"},
}

func (*EssenceReserveStepAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	if arg.CurrentTaskName == "EssenceReserveFilterConfirm" {
		st, err := reserveRun(arg.TaskID)
		if err != nil {
			return reserveFailure(ctx, arg, err)
		}
		raw, err := bestCustomDetail(arg.RecognitionDetail)
		if err != nil {
			return reserveFailure(ctx, arg, err)
		}
		event, err := reserveFilterConfirmation(st.Reserve, raw)
		if err != nil {
			return reserveFailure(ctx, arg, err)
		}
		return applyReserve(ctx, arg, event)
	}
	event, ok := reserveSteps[arg.CurrentTaskName]
	if !ok {
		return reserveFailure(ctx, arg, fmt.Errorf("unknown reserve step %s", arg.CurrentTaskName))
	}
	return applyReserve(ctx, arg, event)
}

func (a *EssenceReserveCountAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	if arg.CurrentTaskName != "EssenceReserveCheckFilterCount" {
		return reserveFailure(ctx, arg, fmt.Errorf("unknown reserve count node %s", arg.CurrentTaskName))
	}
	detail, err := recogtarget.SelectDetail(ctx, arg.CurrentTaskName, arg.RecognitionDetail)
	if err != nil {
		return reserveFailure(ctx, arg, err)
	}
	text, ok := firstOCRText(detail)
	if !ok {
		return reserveFailure(ctx, arg, fmt.Errorf("filter result count OCR is empty"))
	}
	total, err := parseReserveCount(text)
	if err != nil {
		return reserveFailure(ctx, arg, err)
	}
	return applyReserve(ctx, arg, reserve.Event{Kind: reserve.Count, Total: total})
}

func parseReserveCount(text string) (int, error) {
	text = strings.TrimSpace(text)
	total, err := strconv.Atoi(text)
	if err == nil && total >= 0 {
		return total, nil
	}
	return 0, fmt.Errorf("invalid filter result count %q", text)
}

func (a *EssenceReserveAdvanceAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	raw, err := bestCustomDetail(arg.RecognitionDetail)
	if err != nil {
		return reserveFailure(ctx, arg, err)
	}
	var grid reserve.Grid
	if err := json.Unmarshal(raw, &grid); err != nil {
		return reserveFailure(ctx, arg, fmt.Errorf("parse grid detail: %w", err))
	}
	return applyReserve(ctx, arg, reserve.Event{Kind: reserve.GridObserved, Grid: &grid})
}

func (a *EssenceReserveDecisionAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	st, err := reserveRun(arg.TaskID)
	if err != nil {
		return reserveFailure(ctx, arg, err)
	}
	item, err := st.reserveDetail()
	if err != nil {
		return reserveFailure(ctx, arg, err)
	}
	var mark string
	switch arg.CurrentTaskName {
	case "EssenceReserveDecisionLocked":
		mark = "lock"
	case "EssenceReserveDecisionDiscarded":
		mark = "discard"
	case "EssenceReserveDecision":
		mark = "none"
	default:
		return reserveFailure(ctx, arg, fmt.Errorf("unknown detail mark node %s", arg.CurrentTaskName))
	}
	return applyReserve(ctx, arg, reserve.Event{Kind: reserve.DetailObserved, Item: item, DetailMark: mark})
}

// 第三个词条名先于等级返回，必须等三个词条及等级全部到齐后才能提交本次观测。
func (st *RunState) reserveDetail() (*reserve.Item, error) {
	for i, skill := range st.CurrentSkills {
		if skill == "" || st.CurrentSkillLevels[i] == 0 {
			return nil, fmt.Errorf("incomplete reserve detail at slot %d", i+1)
		}
	}
	resolved, err := st.MatchEngine.ResolveOCR(matchapi.OCRInput{Skills: st.CurrentSkills, Levels: st.CurrentSkillLevels})
	if err != nil {
		return nil, err
	}
	if resolved == nil {
		return nil, fmt.Errorf("reserve detail does not contain three distinct skill pools")
	}
	return &reserve.Item{SkillIDs: resolved.SkillIDs, Levels: resolved.Levels}, nil
}

func (a *EssenceReserveThumbResultAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	st, err := reserveRun(arg.TaskID)
	if err != nil {
		return reserveFailure(ctx, arg, err)
	}
	switch arg.CurrentTaskName {
	case "EssenceReserveThumbUpdated":
		st.trace.entry(log.Debug(), arg.CurrentTaskName, "thumbnail_updated").Int("group", st.Reserve.Combination+1).Msg("reserve thumbnail")
	case "EssenceReserveThumbTimeout":
		st.trace.entry(log.Debug(), arg.CurrentTaskName, "thumbnail_wait_expired").Int("group", st.Reserve.Combination+1).Msg("reserve thumbnail")
		// 如果下一步仍要复用当前页面，必须等缩略图显示新标记才能继续。
		if st.Reserve.ReusesPage() {
			return reserveFailure(ctx, arg, errors.New(i18n.T("essencefilter.reserve.thumbnail_timeout")))
		}
	default:
		return reserveFailure(ctx, arg, fmt.Errorf("unexpected thumbnail result %s", arg.CurrentTaskName))
	}
	return true
}

func (a *EssenceReserveFailAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	// 页面导航和排序校验可能在初始化之前就失败。
	st := startReserve(arg.TaskID, arg.CurrentTaskName)
	if arg.CurrentTaskName == "EssenceReserveWrongSort" {
		st.trace.end("failed", arg.CurrentTaskName, "inventory sort could not be confirmed", nil)
		maafocus.Print(ctx, i18n.T("essencefilter.reserve.wrong_sort"))
		return false
	}
	return reserveFailure(ctx, arg, fmt.Errorf("pipeline stopped at %s", arg.CurrentTaskName))
}

func reserveRun(taskID int64) (*RunState, error) {
	st := currentRun
	if st == nil || st.Reserve == nil || st.MatchEngine == nil || st.trace == nil || st.TaskID != taskID {
		return nil, fmt.Errorf("reserve run state is unavailable")
	}
	return st, nil
}

func applyReserve(ctx *maa.Context, arg *maa.CustomActionArg, event reserve.Event) bool {
	st, err := reserveRun(arg.TaskID)
	if err != nil {
		return reserveFailure(ctx, arg, err)
	}
	decision, err := st.evaluateReserve(arg.CurrentTaskName, event)
	if err != nil {
		return reserveFailure(ctx, arg, err)
	}
	if err := routeReserve(ctx, arg.CurrentTaskName, event.Kind, decision, st); err != nil {
		return reserveFailure(ctx, arg, err)
	}
	return true
}

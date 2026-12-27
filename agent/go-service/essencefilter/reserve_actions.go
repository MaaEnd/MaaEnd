package essencefilter

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/matchapi"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reserve"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reservelog"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/i18n"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/maafocus"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/recogtarget"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
)

// EssenceReserveInitAction initializes the independent reserve plan and shared grid nodes.
type EssenceReserveInitAction struct{}

// EssenceReserveNextCombinationAction advances only after a group has been verified.
type EssenceReserveNextCombinationAction struct{}

// EssenceReserveCountAction checks group filter counts and starts or completes scans.
type EssenceReserveCountAction struct{}

// EssenceReserveAdvanceAction records the C++ grid selection before Pipeline opens its detail.
type EssenceReserveAdvanceAction struct{}

// EssenceReserveDecisionAction checks canonical OCR against the frozen reserve plan.
type EssenceReserveDecisionAction struct{}

// EssenceReserveConfirmAction records a UI state confirmed by a Pipeline recognition node.
type EssenceReserveConfirmAction struct{}

// EssenceReserveThumbResultAction records how the thumbnail wait ended.
type EssenceReserveThumbResultAction struct{}

// EssenceReserveStageEndAction validates a complete scan against the original filter count.
type EssenceReserveStageEndAction struct{}

// EssenceReserveFailAction reports a failed or inconsistent reserve run without continuing.
type EssenceReserveFailAction struct{}

var (
	_ maa.CustomActionRunner = &EssenceReserveThumbResultAction{}
	_ maa.CustomActionRunner = &EssenceReserveInitAction{}
	_ maa.CustomActionRunner = &EssenceReserveNextCombinationAction{}
	_ maa.CustomActionRunner = &EssenceReserveCountAction{}
	_ maa.CustomActionRunner = &EssenceReserveAdvanceAction{}
	_ maa.CustomActionRunner = &EssenceReserveDecisionAction{}
	_ maa.CustomActionRunner = &EssenceReserveConfirmAction{}
	_ maa.CustomActionRunner = &EssenceReserveStageEndAction{}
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
	st.MatchEngine, st.PipelineOpts, st.Reserve = engine, *opts, state
	st.trace.write(reservelog.Record{
		Event: reservelog.Ready, Pools: pools, Groups: len(state.Combinations), StartGroup: state.StartGroup, KeepCount: state.KeepCount,
		RuleVersion: reserve.RuleVersion, DataVersion: engine.DataVersion(), Node: arg.CurrentTaskName,
	})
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
	// Match the task's nine significant digits on both 32- and 64-bit hosts.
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

func (a *EssenceReserveNextCombinationAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	return applyReserve(ctx, arg, reserve.Event{Kind: reserve.NextGroup})
}

func (a *EssenceReserveCountAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	switch arg.CurrentTaskName {
	case "EssenceReserveReadCount", "EssenceReserveAtTop":
		return applyReserve(ctx, arg, reserve.Event{Kind: reserve.BeginScan, AtTop: arg.CurrentTaskName == "EssenceReserveAtTop"})
	case "EssenceReserveBelowTop":
		return applyReserve(ctx, arg, reserve.Event{Kind: reserve.BelowTop})
	case "EssenceReserveCheckFilterCount":
		// Only the initial filter selection supplies a group count.
	default:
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
	detail := arg.RecognitionDetail
	if detail == nil || detail.Results == nil || detail.Results.Best == nil {
		return reserveFailure(ctx, arg, fmt.Errorf("grid recognition detail is empty"))
	}
	custom, ok := detail.Results.Best.AsCustom()
	if !ok || custom == nil {
		return reserveFailure(ctx, arg, fmt.Errorf("grid result is not Custom recognition"))
	}
	var grid reserve.Grid
	if err := json.Unmarshal([]byte(custom.Detail), &grid); err != nil {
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
		st.unresolvedDetail(arg.CurrentTaskName, err.Error())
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

// The third name arrives before its level. Only a complete set belongs to this observation.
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

func (a *EssenceReserveConfirmAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	var params struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal([]byte(arg.CustomActionParam), &params); err != nil {
		return reserveFailure(ctx, arg, err)
	}
	return applyReserve(ctx, arg, reserve.Event{Kind: reserve.MarkConfirmed, Confirmation: params.Kind})
}

func (a *EssenceReserveThumbResultAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	st, err := reserveRun(arg.TaskID)
	if err != nil {
		return reserveFailure(ctx, arg, err)
	}
	switch arg.CurrentTaskName {
	case "EssenceReserveThumbUpdated":
		st.trace.feedback(arg.CurrentTaskName, "thumbnail_updated", "")
	case "EssenceReserveThumbTimeout":
		st.trace.feedback(arg.CurrentTaskName, "thumbnail_wait_expired", "")
		// An inline mark reuses the current scan. Never advance that queue
		// unless the pending item's new mark has appeared on its thumbnail.
		if st.Reserve.ReusesPage() {
			return reserveFailure(ctx, arg, errors.New(i18n.T("essencefilter.reserve.thumbnail_timeout")))
		}
	default:
		return reserveFailure(ctx, arg, fmt.Errorf("unexpected thumbnail result %s", arg.CurrentTaskName))
	}
	return true
}

func (a *EssenceReserveStageEndAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	return applyReserve(ctx, arg, reserve.Event{Kind: reserve.ScanEnd})
}

func (a *EssenceReserveFailAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	// Navigation and sort validation can fail before initialization.
	st := startReserve(arg.TaskID, arg.CurrentTaskName)
	if arg.CurrentTaskName == "EssenceReserveWrongSort" {
		st.trace.end(reservelog.Failed, arg.CurrentTaskName, "inventory sort could not be confirmed", nil)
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

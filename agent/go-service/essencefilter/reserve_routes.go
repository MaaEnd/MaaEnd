package essencefilter

import (
	"fmt"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reserve"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reservelog"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/i18n"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/maafocus"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
)

// Only the live adapter knows the Pipeline names. In particular, an exhausted
// page must explicitly choose SwipeNext, even after a skipped cell.
var reserveDestinations = map[string]string{
	reserve.PrepareGroup:         "EssenceReservePrepareGroup",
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

// reserveRoute describes the single dynamic exit, including the intermediate
// Save click for a nonempty filter and the deferred rescan after marking.
func reserveRoute(node, kind, intent string) (source, target string, err error) {
	target, ok := reserveDestinations[intent]
	if !ok {
		return "", "", fmt.Errorf("unsupported reserve intent %q", intent)
	}
	switch {
	case kind == reserve.MarkConfirmed:
		source = "EssenceReserveRescan"
	case kind == reserve.Count && intent == reserve.StartScan:
		source, target = node, "EssenceReserveSaveFilter"
	default:
		source = node
	}
	return source, target, nil
}

func routeReserve(ctx *maa.Context, node, kind string, d reserve.Decision, st *RunState) error {
	s := st.Reserve
	switch d.Intent {
	case reserve.Continue:
		return ctx.OverrideNext(node, []maa.NextItem{{Name: reserveFilterNext(s.FilterConfirmed)}})
	case reserve.Finish:
		return finishReserve(ctx, node, st)
	case reserve.PrepareGroup:
		st.reportReserveProgress(ctx)
		if err := configureReserveFilter(ctx, s.CompletedGroups); err != nil {
			return err
		}
		if node == "EssenceReserveNextEmptyCombination" {
			// Zero results disable Save. Keep the verified selections in this dialog.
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
		// The old C++ pending cell is needed until the thumbnail wait ends.
		// The new epoch is only sent by the subsequent BeginScan.
		if err := ctx.OverridePipeline(map[string]any{
			"EssenceReserveThumbUpdated": map[string]any{
				"recognition": map[string]any{"type": "Custom", "param": map[string]any{
					"custom_recognition":       "EssenceGridPendingThumbRecognition",
					"custom_recognition_param": map[string]any{"thumb_state": d.Thumb},
				}},
			},
		}); err != nil {
			return err
		}
	}
	return ctx.OverrideNext(source, []maa.NextItem{{Name: target}})
}

// Reset the target on every fresh scan, including after a changed thumbnail.
// Updating the next recognition leaves the current cell available to the
// thumbnail check until EssenceReserveGridAdvance is actually invoked.
func reserveScanOverride(s *reserve.State, pos *reserve.Position) map[string]any {
	var target any
	if pos != nil {
		target = map[string]any{"row": pos.Row, "col": pos.Col, "scan_epoch": s.Epoch}
	}
	return map[string]any{
		"EssenceReserveGridAdvance": map[string]any{
			"attach": map[string]any{"scan_epoch": s.Epoch, "group_size": s.Total},
			"recognition": map[string]any{"type": "Custom", "param": map[string]any{
				"custom_recognition":       "EssenceReserveGridAdvanceRecognition",
				"custom_recognition_param": map[string]any{"revisit": target},
			}},
		},
	}
}

// The initial Pipeline resets and selects all three options. From the second
// group onwards remove the old check before selecting each changed option.
func configureReserveFilter(ctx *maa.Context, completed int) error {
	if completed != 1 {
		return nil
	}
	return ctx.OverridePipeline(map[string]any{
		"EssenceReserveOpenFilter":        map[string]any{"next": []string{"EssenceReserveFilterSlot1Clear", "EssenceReserveFilterScrollTop"}},
		"EssenceReserveFilterScrollTop":   map[string]any{"next": []string{"EssenceReserveFilterSlot1Clear"}},
		"EssenceReserveFilterScrollSlot2": map[string]any{"next": []string{"EssenceReserveFilterSlot2Clear"}},
		"EssenceReserveFilterScrollSlot3": map[string]any{"next": []string{"EssenceReserveFilterSlot3Clear"}},
	})
}

func reserveFilterNext(confirmed [3]bool) string {
	if !confirmed[1] {
		return "EssenceReserveFilterScrollSlot2"
	}
	if !confirmed[2] {
		return "EssenceReserveFilterScrollSlot3"
	}
	return "EssenceReserveCheckFilterCount"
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

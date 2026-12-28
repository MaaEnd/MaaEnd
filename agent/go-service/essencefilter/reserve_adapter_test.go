package essencefilter

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reserve"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

func TestReserveRoute(t *testing.T) {
	const (
		count    = "EssenceReserveCheckFilterCount"
		end      = "EssenceReserveStageEnd"
		save     = "EssenceReserveSaveFilter"
		grid     = "EssenceReserveGridAdvance"
		decision = "EssenceReserveDecision"
		rescan   = "EssenceReserveRescan"
	)
	for _, tc := range []struct{ node, kind, intent, source, target string }{
		{count, reserve.Count, reserve.CloseEmptyFilter, count, "EssenceReserveCloseEmptyFilter"},
		{count, reserve.Count, reserve.NextEmptyCombination, count, "EssenceReserveNextEmptyCombination"},
		{count, reserve.Count, reserve.StartScan, count, save},
		{end, reserve.ScanEnd, reserve.StartScan, end, "EssenceReserveReadCount"},
		{end, reserve.ScanEnd, reserve.ReturnTop, end, "EssenceReserveReturnToTop"},
		{end, reserve.ScanEnd, reserve.NextCombination, end, "EssenceReserveNextCombination"},
		{"EssenceReserveConfirmDiscarded", reserve.MarkConfirmed, reserve.NextCombination, rescan, "EssenceReserveNextCombination"},
		{"EssenceReserveBelowTop", reserve.BelowTop, reserve.SwipeBack, "EssenceReserveBelowTop", "EssenceReserveSwipeBack"},
		{grid, reserve.GridObserved, reserve.Advance, grid, grid},
		{grid, reserve.GridObserved, reserve.OpenDetail, grid, "EssenceReserveGridClickPending"},
		{grid, reserve.GridObserved, reserve.Swipe, grid, "EssenceReserveGridSwipeNext"},
		{grid, reserve.GridObserved, reserve.StageEnd, grid, "EssenceReserveStageEnd"},
		{decision, reserve.DetailObserved, reserve.EnsureLocked, decision, "EssenceReserveClickLock"},
		{decision, reserve.DetailObserved, reserve.EnsureDiscarded, decision, "EssenceReserveClickDiscard"},
		{"EssenceReserveConfirmDiscarded", reserve.MarkConfirmed, reserve.Advance, rescan, grid},
		{"EssenceReserveConfirmLocked", reserve.MarkConfirmed, reserve.StartScan, rescan, "EssenceReserveReadCount"},
		{"EssenceReserveConfirmDiscarded", reserve.MarkConfirmed, reserve.ReturnTop, rescan, "EssenceReserveReturnToTop"},
	} {
		source, target, err := reserveRoute(tc.node, tc.kind, tc.intent)
		if err != nil || source != tc.source || target != tc.target {
			t.Errorf("%s/%s: got %s -> %s, %v, want %s -> %s", tc.node, tc.intent, source, target, err, tc.source, tc.target)
		}
	}
	if _, _, err := reserveRoute(grid, reserve.GridObserved, "unknown"); err == nil {
		t.Fatal("accepted unknown intent")
	}
}

func TestItemOCRDetailOnlyReserveReadsNode(t *testing.T) {
	// 传入空上下文，确保任何读取节点定义的尝试都会失败。
	arg := &maa.CustomActionArg{
		CurrentTaskName:   "EssenceFilterCheckItemSlot1",
		RecognitionDetail: &maa.RecognitionDetail{Algorithm: "OCR", Hit: true},
	}
	for _, mode := range []InitMode{InitModeFilter, InitModeInventory, InitModeScreenAndReport, InitModeAfterBattle} {
		st := &RunState{PipelineOpts: EssenceFilterOptions{Mode: mode}}
		got, err := st.itemOCRDetail(nil, arg)
		if err != nil || got != arg.RecognitionDetail {
			t.Errorf("%s: expected original OCR detail without a node lookup, got %v, %v", mode, got, err)
		}
	}

	st := &RunState{Reserve: &reserve.State{}}
	arg.CurrentTaskName = "EssenceReserveCheckItemSlot1"
	arg.RecognitionDetail = &maa.RecognitionDetail{Algorithm: "And", Hit: true}
	if _, err := st.itemOCRDetail(nil, arg); err == nil {
		t.Fatal("reserve accepted an And result without reading its OCR target")
	}
}

func TestReserveDetailRequiresFreshOCR(t *testing.T) {
	st := &RunState{
		CurrentSkills:      [3]string{"a", "b", "c"},
		CurrentSkillLevels: [3]int{1, 2, 3},
	}
	st.clearReserveDetail()
	if st.CurrentSkills != [3]string{} || st.CurrentSkillLevels != [3]int{} {
		t.Fatal("previous cell's OCR survived the start of another detail")
	}
	st.CurrentSkills = [3]string{"a", "b", "c"}
	st.CurrentSkillLevels = [3]int{1, 2, 0}
	if _, err := st.reserveDetail(); err == nil {
		t.Fatal("accepted three names before the last level arrived")
	}
	st.CurrentSkillLevels[2], st.CurrentSkills[1] = 3, ""
	if _, err := st.reserveDetail(); err == nil {
		t.Fatal("accepted a missing skill")
	}
}

func captureReserveLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	oldLogger, oldRun := log.Logger, currentRun
	t.Cleanup(func() {
		log.Logger, currentRun = oldLogger, oldRun
	})
	log.Logger = zerolog.New(&buf)
	currentRun = nil
	return &buf
}

func reserveLogEvents(t *testing.T, buf *bytes.Buffer) []string {
	t.Helper()
	var events []string
	for line := range bytes.Lines(buf.Bytes()) {
		var entry struct {
			Component string
			Event     string
			RunID     string `json:"run_id"`
		}
		if err := json.Unmarshal(line, &entry); err != nil {
			t.Fatalf("bad reserve log %s (%v)", line, err)
		}
		if entry.Component != "EssenceReserve" {
			continue
		}
		if entry.RunID == "" {
			t.Fatalf("missing run ID in %s", line)
		}
		events = append(events, entry.Event)
	}
	return events
}

func TestReserveInterruptedDuringNavigation(t *testing.T) {
	buf := captureReserveLogs(t)
	sink := &runStateResetSink{}
	detail := maa.TaskerTaskDetail{TaskID: 7, Entry: "EssenceReserveMain"}
	sink.OnTaskerTask(nil, maa.EventStatusStarting, detail)
	sink.OnTaskerTask(nil, maa.EventStatusFailed, detail)
	sink.OnTaskerTask(nil, maa.EventStatusFailed, detail)
	if events := reserveLogEvents(t, buf); currentRun != nil || !slices.Equal(events, []string{"start", "interrupted"}) {
		t.Fatalf("task leaked state or repeated its terminal log: %v", events)
	}
}

func TestReserveDiscardDiagnostics(t *testing.T) {
	buf := captureReserveLogs(t)
	st := startReserve(7, "EssenceReserveMain")
	s, err := reserve.NewWithCount([3][]int{{4}, {2}, {6}}, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	st.Reserve = s
	step := func(node string, e reserve.Event) {
		t.Helper()
		if _, err := st.evaluateReserve(node, e); err != nil {
			t.Fatal(err)
		}
	}
	step("EssenceReserveNextCombination", reserveSteps["EssenceReserveNextCombination"])
	for slot := 1; slot <= 3; slot++ {
		step("EssenceReserveFilterConfirm", reserve.Event{Kind: reserve.FilterConfirmed, Slot: slot})
	}
	step("EssenceReserveCheckFilterCount", reserve.Event{Kind: reserve.Count, Total: 2})
	step("EssenceReserveReadCount", reserveSteps["EssenceReserveReadCount"])
	zero, one, two, equipped := 0, 1, 2, false
	step("EssenceReserveGridAdvance", reserve.Event{Kind: reserve.GridObserved, Grid: &reserve.Grid{
		Success: true, ScanEpoch: &one, Columns: 9, CumulativeGrid: &two, SelectedRow: &zero, SelectedCol: &zero,
		SelectedEquipped: &equipped, SelectedQuality: "flawless_gold", SelectedThumb: "none", RemainingEligible: &one,
	}})
	step("EssenceReserveDecision", reserve.Event{Kind: reserve.DetailObserved, DetailMark: "none",
		Item: &reserve.Item{SkillIDs: s.CombinationIDs(), Levels: [3]int{1, 1, 1}}})
	step("EssenceReserveConfirmDiscarded", reserveSteps["EssenceReserveConfirmDiscarded"])
	if !st.trace.end("failed", "EssenceReserveFail", "lost page", s) || st.trace.end("interrupted", "", "", s) {
		t.Fatal("expected one terminal event")
	}
	if got := reserveLogEvents(t, buf); !slices.Equal(got, []string{"start", "count", "detail_observed", "mark_confirmed", "failed"}) {
		t.Fatalf("log events %v", got)
	}
	lines := bytes.Split(buf.Bytes(), []byte{'\n'})
	var decision struct {
		Decision            reserve.Decision
		Group, Count, Epoch int
	}
	if err := json.Unmarshal(lines[2], &decision); err != nil || decision.Group != 1 || decision.Count != 2 ||
		decision.Epoch != 1 || decision.Decision.Reason != "early_surplus_111" || decision.Decision.Basis == nil ||
		decision.Decision.Basis.Remaining == nil || *decision.Decision.Basis.Remaining != 1 {
		t.Fatalf("missing discard evidence: %s (%v)", lines[2], err)
	}
	for _, line := range lines[3:5] {
		var outcome struct{ Stats reserve.Stats }
		if err := json.Unmarshal(line, &outcome); err != nil || outcome.Stats.AddedDiscards != 1 {
			t.Fatalf("missing confirmed discard: %s (%v)", line, err)
		}
	}
}

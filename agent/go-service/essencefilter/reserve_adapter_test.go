package essencefilter

import (
	"bytes"
	"slices"
	"testing"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/matchapi"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reserve"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reservelog"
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
		rawSkills:          [3]string{"A", "B", "C"},
		rawLevels:          [3]string{"+1", "+2", "+3"},
	}
	st.clearReserveDetail()
	if st.CurrentSkills != [3]string{} || st.CurrentSkillLevels != [3]int{} ||
		st.rawSkills != [3]string{} || st.rawLevels != [3]string{} {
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
	oldLogger, oldTrace, oldRun := log.Logger, activeReserveTrace.Load(), currentRun
	t.Cleanup(func() {
		log.Logger, currentRun = oldLogger, oldRun
		activeReserveTrace.Store(oldTrace)
	})
	log.Logger = zerolog.New(&buf)
	currentRun = nil
	return &buf
}

func TestReserveTraceRoundTrip(t *testing.T) {
	for _, status := range []string{reservelog.Success, reservelog.Failed} {
		t.Run(status, func(t *testing.T) {
			buf := captureReserveLogs(t)

			pools := [3][]int{{3}, {4}, {9}}
			s, err := reserve.NewWithCount(pools, 1, 2)
			if err != nil {
				t.Fatal(err)
			}
			st := &RunState{TaskID: 7, Reserve: s, trace: newReserveTrace(7, "EssenceReserveInit")}
			st.trace.write(reservelog.Record{
				Event: reservelog.Ready, Pools: pools, Groups: 1, RuleVersion: reserve.RuleVersion,
				StartGroup: s.StartGroup, KeepCount: s.KeepCount,
			})
			step := func(node string, input reserve.Event) {
				t.Helper()
				if _, err := st.evaluateReserve(node, input); err != nil {
					t.Fatal(err)
				}
			}
			const next = "EssenceReserveNextCombination"
			const count = "EssenceReserveCheckFilterCount"
			step(next, reserve.Event{Kind: reserve.NextGroup})
			for slot := 1; slot <= 3; slot++ {
				if slot == 3 && status == reservelog.Failed {
					break
				}
				step("EssenceReserveFilterConfirm", reserve.Event{Kind: reserve.FilterConfirmed, Slot: slot})
			}
			sink := &reserveEventSink{}
			for range 2 {
				sink.OnNodeRecognition(nil, maa.EventStatusFailed, maa.NodeRecognitionDetail{TaskID: 7, Name: count})
			}
			node, message := next, ""
			_, err = st.evaluateReserve(count, reserve.Event{Kind: reserve.Count, Total: 0})
			if status == reservelog.Failed {
				if err == nil {
					t.Fatal("accepted an empty count without all three confirmations")
				}
				node, message = count, err.Error()
			} else {
				if err != nil {
					t.Fatal(err)
				}
				step(next, reserve.Event{Kind: reserve.NextGroup})
			}
			if !st.trace.end(status, node, message, s) || st.trace.end(reservelog.Interrupted, "", "", s) || traceFor(st.TaskID) != nil {
				t.Fatal("trace did not close exactly once")
			}
			st.trace.feedback(count, "late_feedback")
			checkReserveRecording(t, buf.Bytes(), status, node, message)
		})
	}
}

func TestReserveInterruptedDuringNavigation(t *testing.T) {
	buf := captureReserveLogs(t)
	sink := &runStateResetSink{}
	detail := maa.TaskerTaskDetail{TaskID: 7, Entry: "EssenceReserveMain"}
	sink.OnTaskerTask(nil, maa.EventStatusStarting, detail)
	trace := traceFor(7)
	if trace == nil || traceFor(8) != nil || trace != startReserve(7, "EssenceReserveInit").trace {
		t.Fatal("the task and its first action must share a single trace")
	}
	sink.OnTaskerTask(nil, maa.EventStatusFailed, detail)
	sink.OnTaskerTask(nil, maa.EventStatusFailed, detail)
	if currentRun != nil || traceFor(7) != nil {
		t.Fatal("interrupted task left active state")
	}
	var events []string
	for line := range bytes.Lines(buf.Bytes()) {
		r, matched, err := reservelog.Decode(line)
		if err != nil {
			t.Fatal(err)
		}
		if matched {
			events = append(events, r.Event)
		}
	}
	if len(events) != 2 || events[0] != reservelog.Start || events[1] != reservelog.Interrupted {
		t.Fatalf("unexpected events %v", events)
	}
}

func TestReserveOperationDiagnostics(t *testing.T) {
	buf := captureReserveLogs(t)
	st := startReserve(7, "EssenceReserveMain")
	st.Reserve = &reserve.State{Epoch: 3, Stats: reserve.Stats{AddedLocks: 1}}
	st.MatchEngine = &matchapi.Engine{}
	sink := &reserveEventSink{}
	sink.OnNodeAction(nil, maa.EventStatusSucceeded, maa.NodeActionDetail{TaskID: 8, Name: "EssenceReserveGridClickPending"})
	sink.OnNodeAction(nil, maa.EventStatusSucceeded, maa.NodeActionDetail{TaskID: 7, Name: "EssenceReserveDecision"})
	for _, node := range []string{"EssenceReserveFilterScroll", "EssenceReserveFilterClear", "EssenceReserveFilterSelect",
		"EssenceReserveFilterConfirm", "EssenceReserveClickLock"} {
		sink.OnNodeAction(nil, maa.EventStatusSucceeded, maa.NodeActionDetail{TaskID: 7, Name: node})
	}
	thumb := &EssenceReserveThumbResultAction{}
	for _, node := range []string{"EssenceReserveThumbUpdated", "EssenceReserveThumbTimeout"} {
		if !thumb.Run(nil, &maa.CustomActionArg{TaskID: 7, CurrentTaskName: node}) {
			t.Fatal("missing thumbnail feedback", node)
		}
	}
	sink.OnNodeAction(nil, maa.EventStatusFailed, maa.NodeActionDetail{TaskID: 7, Name: "EssenceReserveGridSwipeNext"})
	sink.OnNodeNextList(nil, maa.EventStatusFailed, maa.NodeNextListDetail{TaskID: 7, Name: "EssenceReserveGridAdvance"})
	if st.Reserve.Epoch != 3 || st.Reserve.Stats != (reserve.Stats{AddedLocks: 1}) {
		t.Fatal("operation feedback changed the confirmed state")
	}
	var got []string
	for line := range bytes.Lines(buf.Bytes()) {
		r, _, err := reservelog.Decode(line)
		if err != nil {
			t.Fatal(err)
		}
		if r.Event == reservelog.Feedback {
			got = append(got, r.Node+" "+r.Feedback)
		}
	}
	want := []string{
		"EssenceReserveFilterScroll action_sent", "EssenceReserveFilterClear action_sent", "EssenceReserveFilterSelect action_sent",
		"EssenceReserveClickLock action_sent", "EssenceReserveThumbUpdated thumbnail_updated", "EssenceReserveThumbTimeout thumbnail_wait_expired",
		"EssenceReserveGridSwipeNext action_failed", "EssenceReserveGridAdvance next_list_failed",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func checkReserveRecording(t *testing.T, data []byte, status, node, message string) {
	t.Helper()
	var replay *reserve.State
	var runID string
	var seq, misses, terminals int
	for line := range bytes.Lines(data) {
		r, matched, err := reservelog.Decode(line)
		seq++
		if err != nil || !matched || r.Seq != seq || r.TaskID != 7 || terminals != 0 {
			t.Fatalf("unexpected record at seq=%d: %s (%v)", seq, line, err)
		}
		switch r.Event {
		case reservelog.Start:
			if seq != 1 {
				t.Fatalf("unexpected start at seq=%d", seq)
			}
			runID = r.RunID
		case reservelog.Ready:
			replay, err = reserve.NewWithCount(r.Pools, r.StartGroup, r.KeepCount)
			if err != nil || r.RuleVersion != reserve.RuleVersion || seq != 2 || replay.KeepCount != 2 {
				t.Fatalf("invalid initialization: %s (%v)", line, err)
			}
		case reservelog.Step:
			if replay == nil || r.Observation == nil {
				t.Fatalf("missing replay inputs: %s", line)
			}
			d, err := replay.Apply(*r.Observation)
			if err != nil {
				if r.Decision != nil || err.Error() != r.Error || r.Error != message {
					t.Fatalf("unexpected replay error %v for %s", err, line)
				}
			} else if r.Decision == nil || *r.Decision != d || r.Error != "" {
				t.Fatalf("replayed decision %+v differs from %s", d, line)
			}
		case reservelog.Feedback:
			misses++
			if r.Group != 1 || r.Combination != [3]int{3, 4, 9} || r.Epoch != 1 || r.Feedback != "recognition_miss" {
				t.Fatalf("unexpected diagnostic: %s", line)
			}
		case status:
			terminals++
			if status == reservelog.Success && (r.Group != 0 || r.Epoch != 0 || r.Phase != "") {
				t.Fatalf("completion referred to a nonexistent group: %s", line)
			}
			if r.Node != node || r.Error != message || replay == nil || replay.Complete != (status == reservelog.Success) ||
				r.Stats == nil || *r.Stats != replay.Stats {
				t.Fatalf("unexpected terminal record: %s", line)
			}
		default:
			t.Fatalf("unexpected event: %s", line)
		}
		if runID == "" || r.RunID != runID {
			t.Fatalf("inconsistent run id: %s", line)
		}
	}
	if misses != 1 || terminals != 1 {
		t.Fatalf("got %d misses and %d terminal events, want one each", misses, terminals)
	}
}

func TestReserveDiscardDiagnostics(t *testing.T) {
	buf := captureReserveLogs(t)
	st := startReserve(7, "EssenceReserveMain")
	pools := [3][]int{{4}, {2}, {6}}
	s, err := reserve.NewWithCount(pools, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	st.Reserve = s
	st.trace.write(reservelog.Record{
		Event: reservelog.Ready, Pools: pools, Groups: 1, RuleVersion: reserve.RuleVersion,
		StartGroup: s.StartGroup, KeepCount: s.KeepCount,
	})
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
	st.rawSkills, st.rawLevels = [3]string{"A", "B", "C"}, [3]string{"+1", "+1", "+1"}
	step("EssenceReserveDecision", reserve.Event{Kind: reserve.DetailObserved, DetailMark: "none",
		Item: &reserve.Item{SkillIDs: s.CombinationIDs(), Levels: [3]int{1, 1, 1}}})
	step("EssenceReserveConfirmDiscarded", reserveSteps["EssenceReserveConfirmDiscarded"])
	if !st.trace.end("failed", "EssenceReserveFail", "lost page", s) || st.trace.end("interrupted", "", "", s) {
		t.Fatal("expected one terminal event")
	}
	var got []string
	for line := range bytes.Lines(buf.Bytes()) {
		r, matched, err := reservelog.Decode(line)
		if err != nil || !matched {
			t.Fatalf("invalid recording: %s (%v)", line, err)
		}
		switch r.Event {
		case reservelog.Start, reservelog.Ready:
			continue
		case reservelog.Step:
			if r.Observation == nil || r.Decision == nil || r.Group != 1 || r.Epoch != 1 {
				t.Fatalf("invalid step: %s", line)
			}
			got = append(got, r.Observation.Kind)
			switch r.Observation.Kind {
			case reserve.Count:
				if r.Observation.Total != 2 {
					t.Fatalf("missing filter count: %s", line)
				}
			case reserve.DetailObserved:
				d := r.Decision
				if d.Reason != "early_surplus_111" || d.Basis == nil || d.Basis.Remaining == nil ||
					*d.Basis.Remaining != 1 || r.RawSkills != st.rawSkills || r.RawLevels != st.rawLevels {
					t.Fatalf("missing discard evidence: %s", line)
				}
			case reserve.MarkConfirmed:
				if r.Observation.Confirmation != "discard" || r.Stats == nil || r.Stats.AddedDiscards != 1 {
					t.Fatalf("missing confirmed discard: %s", line)
				}
			}
		case reservelog.Failed:
			got = append(got, r.Event)
			if r.Stats == nil || r.Stats.AddedDiscards != 1 || r.Error != "lost page" {
				t.Fatalf("missing final statistics: %s", line)
			}
		}
	}
	want := []string{reserve.NextGroup, reserve.FilterConfirmed, reserve.FilterConfirmed, reserve.FilterConfirmed,
		reserve.Count, reserve.BeginScan, reserve.GridObserved, reserve.DetailObserved, reserve.MarkConfirmed, reservelog.Failed}
	if !slices.Equal(got, want) {
		t.Fatalf("recorded events %v, want %v", got, want)
	}
}

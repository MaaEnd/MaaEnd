package reserve

import "testing"

func apply(t *testing.T, s *State, event Event, want string) Decision {
	t.Helper()
	d, err := s.Apply(event)
	if err != nil {
		t.Fatalf("%s: %v", event.Kind, err)
	}
	if want != "" && d.Intent != want || d.Intent == "" || d.Reason == "" {
		t.Fatalf("%s produced %+v, want %q with a reason", event.Kind, d, want)
	}
	return d
}

func reject(t *testing.T, s *State, event Event) {
	t.Helper()
	if d, err := s.Apply(event); err == nil || d != (Decision{}) {
		t.Fatalf("invalid event %+v produced %+v, %v", event, d, err)
	}
}

func testState(t *testing.T) *State {
	t.Helper()
	s, err := NewWithCount([3][]int{{3, 8}, {4}, {9, 14}}, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	apply(t, s, Event{Kind: NextGroup}, PrepareGroup)
	return s
}

func confirmFilter(t *testing.T, s *State) {
	t.Helper()
	for slot := 1; slot <= 3; slot++ {
		apply(t, s, Event{Kind: FilterConfirmed, Slot: slot}, Continue)
	}
}

func TestEmptyGroupsCompleteExactlyOnce(t *testing.T) {
	var pools [3][]int
	for slot, size := range [3]int{5, 12, 14} {
		for i := range size {
			pools[slot] = append(pools[slot], size-i)
		}
	}
	s, err := NewWithCount(pools, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	var changes [3]int
	for i := range 840 {
		apply(t, s, Event{Kind: NextGroup}, PrepareGroup)
		want := [3]int{pools[0][i%5], pools[1][i/5%12], pools[2][i/60]}
		if s.CombinationIDs() != want || s.Complete || s.CompletedGroups != i {
			t.Fatalf("group %d = %v, completed %d, want %v", i, s.CombinationIDs(), s.CompletedGroups, want)
		}
		if s.FilterConfirmed != [3]bool{false, i%5 != 0, i%60 != 0} {
			t.Fatalf("group %d inherited wrong selections: %v", i, s.FilterConfirmed)
		}
		for slot, confirmed := range s.FilterConfirmed {
			if !confirmed {
				reject(t, s, Event{Kind: Count, Total: 0})
				apply(t, s, Event{Kind: FilterConfirmed, Slot: slot + 1}, Continue)
				changes[slot]++
			}
		}
		next := NextEmptyCombination
		if i == 839 {
			next = CloseEmptyFilter
		}
		apply(t, s, Event{Kind: Count, Total: 0}, next)
		if !s.GroupComplete || s.CompletedGroups != i {
			t.Fatal("empty group was counted before confirming the transition")
		}
		reject(t, s, Event{Kind: Count, Total: 0})
	}
	apply(t, s, Event{Kind: NextGroup}, Finish)
	if !s.Complete || s.CompletedGroups != 840 || s.CoveredGroups != 0 || changes != [3]int{840, 168, 14} {
		t.Fatalf("completed %d groups, covered %d, selection counts %v", s.CompletedGroups, s.CoveredGroups, changes)
	}
	reject(t, s, Event{Kind: NextGroup})
}

func TestZeroPrunesOnlyAConfirmedCompleteCombination(t *testing.T) {
	for missing := 1; missing <= 3; missing++ {
		s := testState(t)
		for slot := 1; slot <= 3; slot++ {
			if slot != missing {
				apply(t, s, Event{Kind: FilterConfirmed, Slot: slot}, Continue)
			}
		}
		reject(t, s, Event{Kind: Count, Total: 0})
		if s.GroupComplete || s.CompletedGroups != 0 {
			t.Fatalf("partial filter %d was pruned", missing)
		}
	}
	s := testState(t)
	confirmFilter(t, s)
	apply(t, s, Event{Kind: Count, Total: 0}, NextEmptyCombination)
	reject(t, s, Event{Kind: BeginScan})
	if len(s.Items) != 0 || s.Stats != (Stats{}) {
		t.Fatal("empty combination started inventory or marking")
	}
	apply(t, s, Event{Kind: NextGroup}, PrepareGroup)
	if s.CompletedGroups != 1 || s.GroupComplete || s.Total != -1 || s.FilterConfirmed != [3]bool{false, true, true} {
		t.Fatal("empty combination was not isolated from its successor")
	}
}

type testInput struct {
	cell   Cell
	ids    [3]int
	levels [3]int
}

func gold(col int, mark string, levels [3]int) testInput {
	return testInput{
		cell: Cell{Position: Position{0, col}, Mark: mark, Quality: "flawless_gold"},
		ids:  [3]int{3, 4, 9}, levels: levels,
	}
}

func gridEvent(s *State, cell Cell) Event {
	epoch, total := s.Epoch, s.Total
	return Event{Kind: GridObserved, Grid: &Grid{
		Success: true, SelectedRow: &cell.Position.Row, SelectedCol: &cell.Position.Col,
		SelectedThumb: cell.Mark, SelectedQuality: cell.Quality, SelectedEquipped: &cell.Equipped,
		Columns: 9, CumulativeGrid: &total, ScanEpoch: &epoch,
	}}
}

func pageEvent(s *State, end bool) Event {
	ev := gridEvent(s, Cell{Position: Position{-1, -1}})
	ev.Grid.ReachedEnd = end
	return ev
}

func detailEvent(input testInput) Event {
	return Event{Kind: DetailObserved, DetailMark: input.cell.Mark, Item: &Item{SkillIDs: input.ids, Levels: input.levels}}
}

func visit(t *testing.T, s *State, input testInput) string {
	t.Helper()
	event := gridEvent(s, input.cell)
	if input.cell.Equipped || input.cell.Quality != "flawless_gold" {
		return apply(t, s, event, Advance).Intent
	}
	apply(t, s, event, OpenDetail)
	return apply(t, s, detailEvent(input), "").Intent
}

func begin(t *testing.T, s *State, total int) {
	t.Helper()
	confirmFilter(t, s)
	apply(t, s, Event{Kind: Count, Total: total}, StartScan)
	apply(t, s, Event{Kind: BeginScan}, Advance)
}

func end(t *testing.T, s *State, total int) string {
	t.Helper()
	apply(t, s, pageEvent(s, true), StageEnd)
	if s.Total != total {
		t.Fatalf("expected initial count %d, got %d", total, s.Total)
	}
	return apply(t, s, Event{Kind: ScanEnd}, "").Intent
}

func TestWinnerCostAndTieBreak(t *testing.T) {
	for _, tt := range []struct {
		name   string
		levels [][3]int
		marks  []string
		winner int
	}{
		{"cost over level sum", [][3]int{{2, 2, 1}, {1, 3, 1}}, []string{"lock", "none"}, 1},
		{"existing lock first", [][3]int{{2, 1, 1}, {1, 2, 1}}, []string{"none", "lock"}, 1},
		{"group position", [][3]int{{2, 1, 1}, {1, 2, 1}}, []string{"none", "none"}, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := testState(t)
			begin(t, s, len(tt.levels))
			// 反转观测顺序，验证同分时使用的是组内位置。
			for i := len(tt.levels) - 1; i >= 0; i-- {
				visit(t, s, gold(i, tt.marks[i], tt.levels[i]))
			}
			end(t, s, len(tt.levels))
			if got := s.Winners[0].Cell.Position.Col; got != tt.winner {
				t.Fatalf("winner column = %d, want %d", got, tt.winner)
			}
		})
	}
}

// 每次重扫都反转模拟网格，确保标记变化后必须重新定位，避免测试依赖原坐标。
func run(t *testing.T, inputs []testInput) *State {
	t.Helper()
	return runSwiping(t, inputs, -1)
}

func runSwiping(t *testing.T, inputs []testInput, swipeAt int) *State {
	t.Helper()
	s := testState(t)
	route := ""
	wantRoute := func(visited int) string {
		if swipeAt >= 0 && visited > swipeAt {
			return ReturnTop
		}
		return StartScan
	}
	// 盘点一次，保留项最多操作两次，每颗多余基质最多变更两次。
	for pass := 0; !s.GroupComplete && pass <= 2*len(inputs); pass++ {
		if pass == 0 {
			begin(t, s, len(inputs))
		} else {
			if route == ReturnTop {
				apply(t, s, Event{Kind: BelowTop}, SwipeBack)
			}
			apply(t, s, Event{Kind: BeginScan, AtTop: route == ReturnTop}, Advance)
		}
		restart := false
		for j := range inputs {
			if j == swipeAt {
				apply(t, s, pageEvent(s, false), Swipe)
			}
			i := j
			if pass%2 == 1 {
				i = len(inputs) - 1 - j
			}
			input := inputs[i]
			input.cell.Position = Position{j / 9, j % 9}
			next := visit(t, s, input)
			kind, mark := "", ""
			switch next {
			case Advance:
				continue
			case EnsureLocked:
				kind, mark = "lock", "lock"
			case EnsureDiscarded:
				kind, mark = "discard", "discard"
			default:
				t.Fatalf("unexpected reserve intent %s", next)
			}
			previousEpoch := s.Epoch
			reject(t, s, Event{Kind: NextGroup})
			d := apply(t, s, Event{Kind: MarkConfirmed, Confirmation: kind}, "")
			if (s.GroupComplete && d.Intent != NextCombination) || (!s.GroupComplete && d.Intent != wantRoute(j+1)) {
				t.Fatalf("unexpected route after %s: %+v", kind, d)
			}
			if d.Thumb != mark {
				t.Fatalf("%s confirmation waits for thumbnail %q, want %q", kind, d.Thumb, mark)
			}
			if _, busy := s.CurrentCell(); busy || !s.GroupComplete && (s.Epoch <= previousEpoch || len(s.Seen) != 0 || s.swipes != 0) {
				t.Fatalf("confirmation did not invalidate positions: %s", d.Intent)
			}
			inputs[i].cell.Mark = mark
			route, restart = d.Intent, true
			break
		}
		if !restart {
			route = end(t, s, len(inputs))
			if s.GroupComplete && route != NextCombination || !s.GroupComplete && route != wantRoute(len(inputs)) {
				t.Fatalf("unexpected end route %s, group complete %v", route, s.GroupComplete)
			}
		}
	}
	if !s.GroupComplete {
		t.Fatal("group did not complete")
	}
	return s
}

func TestCleanupReorderedAndIdempotent(t *testing.T) {
	inputs := []testInput{
		gold(0, "lock", [3]int{1, 1, 1}),
		gold(1, "discard", [3]int{1, 2, 3}),
		gold(2, "discard", [3]int{2, 1, 1}),
		gold(3, "none", [3]int{1, 1, 1}),
		gold(4, "discard", [3]int{1, 1, 1}),
		{cell: Cell{Mark: "lock", Quality: "flawless_gold", Equipped: true}},
		{cell: Cell{Mark: "none", Quality: "high_purity_purple"}},
	}
	s := run(t, inputs)
	want := []string{"discard", "lock", "discard", "discard", "discard", "lock", "none"}
	for i, mark := range want {
		if got := inputs[i].cell.Mark; got != mark {
			t.Fatalf("item %d mark = %s, want %s", i, got, mark)
		}
	}
	if s.Stats != (Stats{AddedLocks: 1, RemovedLocks: 1, ClearedDiscards: 1, AddedDiscards: 2}) {
		t.Fatalf("unexpected summary: %+v", s.Stats)
	}
	if repeated := run(t, inputs); repeated.Stats != (Stats{}) {
		t.Fatalf("repeat changed marks: %+v", repeated.Stats)
	}
}

func TestEquivalentLockedDuplicatesKeepExactlyOne(t *testing.T) {
	inputs := []testInput{
		gold(0, "lock", [3]int{1, 1, 1}),
		gold(1, "lock", [3]int{1, 1, 1}),
		gold(2, "lock", [3]int{1, 1, 1}),
	}
	s := run(t, inputs)
	locks := 0
	for _, item := range inputs {
		if item.cell.Mark == "lock" {
			locks++
		} else if item.cell.Mark != "discard" {
			t.Fatalf("111 loser was not discarded: %+v", item)
		}
	}
	if locks != 1 || s.Stats.RemovedLocks != 2 || s.Stats.AddedDiscards != 2 {
		t.Fatalf("unexpected duplicate cleanup: locks %d, stats %+v", locks, s.Stats)
	}
}

func TestEquippedGoldIsExcludedFromWinnerAndDiscard(t *testing.T) {
	for _, sameLevels := range []bool{false, true} {
		// 已装备基质的强化消耗最高，但仍需从另外三颗未装备的强化基质中保留一颗、弃置两颗。
		inputs := []testInput{
			gold(0, "lock", [3]int{6, 6, 3}),
			gold(1, "lock", [3]int{1, 2, 1}),
			gold(2, "lock", [3]int{1, 4, 1}),
			gold(3, "lock", [3]int{2, 1, 1}),
		}
		inputs[0].cell.Equipped = true
		if sameLevels {
			for i := range inputs {
				inputs[i].levels = inputs[0].levels
			}
		}
		s := run(t, inputs)
		if s.Items[0].Resolved != nil || len(s.Winners) == 0 || s.Winners[0].Cell.Equipped ||
			s.Stats != (Stats{RemovedLocks: 2, AddedDiscards: 2}) || inputs[0].cell.Mark != "lock" {
			t.Fatalf("equipped item was included or wrong count: %+v, %+v", inputs, s.Stats)
		}
		kept := 0
		for _, input := range inputs[1:] {
			switch input.cell.Mark {
			case "lock":
				kept++
				if input.levels != inputs[2].levels {
					t.Fatalf("kept lower-cost item: %+v", input)
				}
			case "discard":
			default:
				t.Fatalf("unprocessed item: %+v", input)
			}
		}
		if kept != 1 || run(t, inputs).Stats != (Stats{}) {
			t.Fatalf("expected exactly one stable reserve: %+v", inputs)
		}
	}
}

func TestNoEligibleGoldLeavesAllMarksUntouched(t *testing.T) {
	inputs := []testInput{
		gold(0, "none", [3]int{6, 6, 3}),
		gold(1, "lock", [3]int{1, 1, 1}),
		{cell: Cell{Quality: "high_purity_purple", Mark: "lock"}},
	}
	inputs[0].cell.Equipped, inputs[1].cell.Equipped = true, true
	if s := run(t, inputs); len(s.Winners) != 0 || s.Stats != (Stats{}) || s.Epoch != 1 {
		t.Fatalf("excluded items triggered marking: %+v", s)
	}
}

func TestUpgradedSurplus(t *testing.T) {
	s := testState(t)
	begin(t, s, 2)
	extra := gold(1, "none", [3]int{1, 2, 1})
	visit(t, s, gold(0, "lock", [3]int{1, 4, 1}))
	visit(t, s, extra)
	next := end(t, s, 2)
	if next != StartScan || s.GroupComplete {
		t.Fatal("upgraded surplus incorrectly left unmarked")
	}
	apply(t, s, Event{Kind: BeginScan}, Advance)
	if visit(t, s, extra) != EnsureDiscarded {
		t.Fatal("expected discard for 1/2/1")
	}
	reject(t, s, Event{Kind: NextGroup})
	apply(t, s, Event{Kind: MarkConfirmed, Confirmation: "discard"}, NextCombination)
	if s.Stats != (Stats{AddedDiscards: 1}) {
		t.Fatalf("unexpected marks: %+v", s.Stats)
	}
}

func TestSingle111WinnerIsKept(t *testing.T) {
	inputs := []testInput{gold(0, "discard", [3]int{1, 1, 1})}
	s := run(t, inputs)
	if inputs[0].cell.Mark != "lock" || s.Stats.AddedDiscards != 0 || s.Stats.ClearedDiscards != 1 {
		t.Fatalf("111 winner was not protected: %+v", s.Stats)
	}
}

func TestRescansInPlaceUnlessSwiped(t *testing.T) {
	newInputs := func() []testInput {
		return []testInput{
			gold(0, "none", [3]int{1, 2, 3}),
			gold(1, "lock", [3]int{1, 1, 1}),
		}
	}
	want := Stats{AddedLocks: 1, RemovedLocks: 1, AddedDiscards: 1}
	// 单屏重扫时回顶，或滑动后原地重扫，都会使测试辅助函数报错。
	for _, swipeAt := range []int{-1, 1} {
		if s := runSwiping(t, newInputs(), swipeAt); s.Stats != want {
			t.Fatalf("swipeAt %d: unexpected summary %+v", swipeAt, s.Stats)
		}
	}
}

func TestMultiPageRewindKeepsFilter(t *testing.T) {
	s := testState(t)
	begin(t, s, 1)
	visit(t, s, gold(0, "none", [3]int{1, 2, 3}))
	apply(t, s, pageEvent(s, false), Swipe)
	apply(t, s, pageEvent(s, true), StageEnd)
	apply(t, s, Event{Kind: ScanEnd}, ReturnTop)
	reject(t, s, Event{Kind: FilterConfirmed, Slot: 1})
	reject(t, s, Event{Kind: Count, Total: 1})
	reject(t, s, Event{Kind: BeginScan})
	apply(t, s, Event{Kind: BelowTop}, SwipeBack)
	reject(t, s, Event{Kind: BelowTop})
	apply(t, s, Event{Kind: BeginScan, AtTop: true}, Advance)
	if s.Total != 1 || s.Combination != 0 || s.Phase != Lock {
		t.Fatal("rewinding changed group or count")
	}
}

func TestGroup22UsesDetailMarkAndFinishesInOnePass(t *testing.T) {
	s, err := NewWithCount([3][]int{{1}, {2}, {8, 9}}, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	apply(t, s, Event{Kind: NextGroup}, PrepareGroup)
	begin(t, s, 3)
	for col, mark := range []string{"lock", "discard", "none"} {
		input := gold(col, mark, [3]int{1, 1, 1})
		input.ids = s.CombinationIDs()
		if col == 0 {
			input.levels[1] = 2
		}
		apply(t, s, gridEvent(s, input.cell), OpenDetail)
		if col == 2 {
			// 原先 101 像素的格子裁剪范围漏掉了弃置图标。
			input.cell.Mark = "discard"
		}
		apply(t, s, detailEvent(input), Advance)
		reject(t, s, Event{Kind: NextGroup})
	}
	if end(t, s, 3) != NextCombination || !s.GroupComplete || s.Epoch != 1 || s.Stats != (Stats{}) || s.Winners[0].Cell.Position.Col != 0 {
		t.Fatalf("an already organized group needed another pass: %+v", s)
	}
	apply(t, s, Event{Kind: NextGroup}, PrepareGroup)
	if s.CompletedGroups != 1 || s.CoveredGroups != 1 || s.FilterConfirmed != [3]bool{true, true, false} {
		t.Fatal("wrong group counters or inherited filters")
	}
	// 第二个非空组只需确认发生变化的槽位。
	apply(t, s, Event{Kind: FilterConfirmed, Slot: 3}, Continue)
	apply(t, s, Event{Kind: Count, Total: 1}, StartScan)
	apply(t, s, Event{Kind: BeginScan}, Advance)
	input := gold(0, "lock", [3]int{1, 2, 1})
	input.ids = s.CombinationIDs()
	if visit(t, s, input) != Advance || end(t, s, 1) != NextCombination {
		t.Fatal("second group did not return to the inventory")
	}
	apply(t, s, Event{Kind: NextGroup}, Finish)
}

func TestMissingDetailMarkCannotAuthorizeChanges(t *testing.T) {
	s := testState(t)
	begin(t, s, 1)
	input := gold(0, "lock", [3]int{1, 1, 1})
	apply(t, s, gridEvent(s, input.cell), OpenDetail)
	event := detailEvent(input)
	event.DetailMark = ""
	reject(t, s, event)
	reject(t, s, Event{Kind: MarkConfirmed, Confirmation: "lock"})
	reject(t, s, Event{Kind: NextGroup})
}

func TestCurrentCellSnapshotsBeforeDetailAndConfirmation(t *testing.T) {
	s := testState(t)
	begin(t, s, 1)
	in := gold(0, "none", [3]int{1, 2, 1})
	grid := gridEvent(s, in.cell)
	remaining := 0
	grid.Grid.RemainingEligible = &remaining
	apply(t, s, grid, OpenDetail)
	beforeDetail, ok := s.CurrentCell()
	if !ok || beforeDetail != in.cell {
		t.Fatalf("missing pending grid cell: %+v", beforeDetail)
	}
	in.cell.Mark = "discard" // 详情标记优先于选中格子的缩略图标记。
	apply(t, s, detailEvent(in), EnsureLocked)
	beforeMark, ok := s.CurrentCell()
	if !ok || beforeMark != in.cell {
		t.Fatalf("missing item awaiting confirmation: %+v", beforeMark)
	}
	reject(t, s, Event{Kind: MarkConfirmed, Confirmation: "discard"})
	apply(t, s, Event{Kind: MarkConfirmed, Confirmation: "lock"}, Advance)
	if _, busy := s.CurrentCell(); busy || beforeDetail.Mark != "none" || beforeMark.Mark != "discard" || s.Items[0].Cell.Mark != "lock" {
		t.Fatal("confirmation retained a pending cell or overwrote a previous observation")
	}
}

func TestGroupWaitsForLastDiscardBeforeAdvancing(t *testing.T) {
	s := testState(t)
	keep := gold(0, "none", [3]int{1, 2, 1})
	extra := gold(1, "lock", [3]int{1, 1, 1})
	begin(t, s, 2)
	visit(t, s, keep)
	visit(t, s, extra)
	if end(t, s, 2) != StartScan {
		t.Fatal("inventory did not start marking in the current list")
	}
	for _, step := range []struct {
		input                      testInput
		intent, confirmation, next string
	}{
		{keep, EnsureLocked, "lock", StartScan},
		{extra, EnsureDiscarded, "discard", NextCombination},
	} {
		reject(t, s, Event{Kind: NextGroup})
		reject(t, s, Event{Kind: FilterConfirmed, Slot: 1})
		apply(t, s, Event{Kind: BeginScan}, Advance)
		if got := visit(t, s, step.input); got != step.intent {
			t.Fatalf("got %s, want %s", got, step.intent)
		}
		reject(t, s, Event{Kind: NextGroup})
		apply(t, s, Event{Kind: MarkConfirmed, Confirmation: step.confirmation}, step.next)
	}
	apply(t, s, Event{Kind: NextGroup}, PrepareGroup)
	if s.CompletedGroups != 1 || s.Total != -1 || len(s.Winners) != 0 || s.Stats != (Stats{AddedLocks: 1, RemovedLocks: 1, AddedDiscards: 1}) {
		t.Fatalf("unexpected group transition: %+v", s)
	}
}

func TestMultiPageCoverageAndGroupIsolation(t *testing.T) {
	inputs := make([]testInput, 100)
	for i := range inputs {
		inputs[i] = gold(i, "none", [3]int{2, 1, 1})
	}
	s := runSwiping(t, inputs, 45)
	if len(s.Items) != 100 || !s.GroupComplete || s.Complete || s.CompletedGroups != 0 ||
		s.Stats != (Stats{AddedLocks: 1, AddedDiscards: 99}) {
		t.Fatalf("unexpected multi-page result: %+v", s)
	}
	previousEpoch := s.Epoch
	apply(t, s, Event{Kind: NextGroup}, PrepareGroup)
	if len(s.Items) != 0 || len(s.ExpectedItems) != 0 || len(s.Seen) != 0 || s.Total != -1 ||
		len(s.Winners) != 0 || s.Epoch <= previousEpoch || s.FilterConfirmed != [3]bool{false, true, true} || s.CompletedGroups != 1 || s.CoveredGroups != 1 {
		t.Fatalf("group leaked state: %+v", s)
	}
	reject(t, s, Event{Kind: NextGroup})
}

func TestRejectsIncompleteDuplicateAndUnconfirmedInventory(t *testing.T) {
	s := testState(t)
	reject(t, s, Event{Kind: Count, Total: 2})
	begin(t, s, 2)
	input := gold(0, "none", [3]int{1, 1, 1})
	visit(t, s, input)
	reject(t, s, gridEvent(s, input.cell))
	apply(t, s, pageEvent(s, true), StageEnd)
	reject(t, s, Event{Kind: ScanEnd})
	reject(t, s, Event{Kind: NextGroup})
	if s.Stats != (Stats{}) || s.Phase != Inventory || s.CompletedGroups != 0 {
		t.Fatal("incomplete inventory authorized a plan or mutation")
	}
}

func TestRejectsChangedCombinationLevelsMarksAndCount(t *testing.T) {
	for _, change := range []string{"combination", "levels", "mark", "count"} {
		t.Run(change, func(t *testing.T) {
			s := testState(t)
			input := gold(0, "none", [3]int{1, 2, 3})
			begin(t, s, 1)
			visit(t, s, input)
			end(t, s, 1)
			if change == "count" {
				reject(t, s, Event{Kind: FilterConfirmed, Slot: 1})
				reject(t, s, Event{Kind: Count, Total: 2})
				return
			}
			apply(t, s, Event{Kind: BeginScan}, Advance)
			switch change {
			case "combination":
				input.ids[2] = 14
			case "levels":
				input.levels = [3]int{1, 1, 1}
			case "mark":
				input.cell.Mark = "lock"
			}
			apply(t, s, gridEvent(s, input.cell), OpenDetail)
			reject(t, s, detailEvent(input))
			if s.Stats != (Stats{}) || s.GroupComplete {
				t.Fatal("failed group mutated or completed")
			}
		})
	}
}

func TestInclusiveStartAndNoInheritedFilter(t *testing.T) {
	pools := [3][]int{{3, 8}, {4}, {9, 14}}
	for _, start := range []int{-1, 0, 5} {
		if _, err := NewWithCount(pools, start, 1); err == nil {
			t.Fatalf("accepted start %d", start)
		}
	}
	for start := 1; start <= 4; start++ {
		s, err := NewWithCount(pools, start, 1)
		if err != nil || s.Combination != -1 || s.TotalGroups() != 5-start {
			t.Fatalf("start %d: %+v %v", start, s, err)
		}
		for i := start; i <= 4; i++ {
			apply(t, s, Event{Kind: NextGroup}, PrepareGroup)
			if s.Combination != i-1 || s.CompletedGroups != i-start || (i == start && s.FilterConfirmed != [3]bool{}) {
				t.Fatalf("start %d, current %d: %+v", start, i, s)
			}
			confirmFilter(t, s)
			intent := NextEmptyCombination
			if i == 4 {
				intent = CloseEmptyFilter
			}
			apply(t, s, Event{Kind: Count}, intent)
		}
		apply(t, s, Event{Kind: NextGroup}, Finish)
		if s.CompletedGroups != s.TotalGroups() || s.CoveredGroups != 0 {
			t.Fatalf("incorrect completion counters: %+v", s)
		}
	}
}

func visitQueued(t *testing.T, s *State, in testInput, remaining int, want string) {
	t.Helper()
	ev := gridEvent(s, in.cell)
	ev.Grid.RemainingEligible = &remaining
	apply(t, s, ev, OpenDetail)
	apply(t, s, detailEvent(in), want)
}

func TestDirectMarksWithinInventory(t *testing.T) {
	s := testState(t)
	begin(t, s, 3)
	levels := [3]int{1, 1, 1}
	visitQueued(t, s, gold(0, "lock", levels), 2, EnsureDiscarded)
	reject(t, s, Event{Kind: NextGroup})
	reject(t, s, Event{Kind: MarkConfirmed, Confirmation: "unlock"})
	reject(t, s, gridEvent(s, gold(1, "discard", levels).cell))
	if s.Stats != (Stats{}) {
		t.Fatal("counted changes before confirmation")
	}
	d := apply(t, s, Event{Kind: MarkConfirmed, Confirmation: "discard"}, Advance)
	if d.Thumb != "discard" || s.Items[0].Cell.Mark != "discard" {
		t.Fatal("missing discard confirmation")
	}
	visitQueued(t, s, gold(1, "discard", levels), 1, Advance)
	visitQueued(t, s, gold(2, "discard", levels), 0, EnsureLocked)
	reject(t, s, Event{Kind: MarkConfirmed, Confirmation: "clear_discard"})
	d = apply(t, s, Event{Kind: MarkConfirmed, Confirmation: "lock"}, Advance)
	if d.Thumb != "lock" || end(t, s, 3) != NextCombination || s.Winners[0] != s.Items[2] ||
		s.Epoch != 1 || s.Stats != (Stats{AddedLocks: 1, RemovedLocks: 1, ClearedDiscards: 1, AddedDiscards: 1}) {
		t.Fatalf("unexpected result: %+v", s)
	}
}

func TestOnlyEligibleGoldIsProtectedEvenWhenFollowedByExcludedCells(t *testing.T) {
	s := testState(t)
	begin(t, s, 3)
	visitQueued(t, s, gold(0, "none", [3]int{1, 1, 1}), 0, EnsureLocked)
	apply(t, s, Event{Kind: MarkConfirmed, Confirmation: "lock"}, Advance)
	equipped := gold(1, "lock", [3]int{6, 6, 3})
	equipped.cell.Equipped = true
	visit(t, s, equipped)
	visit(t, s, testInput{cell: Cell{Position: Position{0, 2}, Quality: "high_purity_purple", Mark: "none"}})
	if end(t, s, 3) != NextCombination || s.Winners[0] != s.Items[0] || s.Stats != (Stats{AddedLocks: 1}) {
		t.Fatalf("changed excluded cells or lost the only reserve: %+v", s)
	}
}

func TestNoPrematureDecisionAtPageBoundary(t *testing.T) {
	s := testState(t)
	begin(t, s, 2)
	in := gold(0, "none", [3]int{1, 1, 1})
	ev := gridEvent(s, in.cell)
	cumulative, remaining := 1, 1
	ev.Grid.CumulativeGrid, ev.Grid.RemainingEligible = &cumulative, &remaining
	reject(t, s, ev)
	remaining = -1
	reject(t, s, ev)
	remaining = 0
	apply(t, s, ev, OpenDetail)
	apply(t, s, detailEvent(in), Advance)
	reject(t, s, Event{Kind: MarkConfirmed, Confirmation: "lock"})
}

func TestInvalidInputs(t *testing.T) {
	for _, pools := range [][3][]int{{{}, {1}, {1}}, {{1}, {0}, {1}}, {{1}, {1}, {1, 1}}} {
		if _, err := NewWithCount(pools, 1, 1); err == nil {
			t.Fatalf("invalid pools accepted: %v", pools)
		}
	}
	s := testState(t)
	reject(t, s, Event{Kind: FilterConfirmed, Slot: 4})
	reject(t, s, Event{Kind: "unknown"})
	begin(t, s, 2)
	reject(t, s, Event{Kind: DetailObserved})
	reject(t, s, Event{Kind: GridObserved})
	input := gold(0, "none", [3]int{1, 1, 1})
	visit(t, s, input)
	for _, mutate := range []func(*Grid){
		func(g *Grid) { g.Success = false },
		func(g *Grid) { g.Columns++ },
		func(g *Grid) { *g.CumulativeGrid-- },
		func(g *Grid) { *g.CumulativeGrid++ },
		func(g *Grid) { g.ScanEpoch = nil },
		func(g *Grid) { g.SelectedRow = nil },
		func(g *Grid) { g.SelectedEquipped = nil },
		func(g *Grid) { g.SelectedQuality = "unknown" },
		func(g *Grid) { g.SelectedQuality = "flawles_gold" },
		func(g *Grid) { *g.SelectedCol = g.Columns },
		func(g *Grid) { g.SelectedThumb = "" },
	} {
		ev := gridEvent(s, gold(1, "none", input.levels).cell)
		mutate(ev.Grid)
		reject(t, s, ev)
	}
}

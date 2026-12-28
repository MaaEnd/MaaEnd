package reserve

import (
	"slices"
	"testing"
)

func TestKeepCountMustBePositive(t *testing.T) {
	for _, count := range []int{-1, 0} {
		if _, err := NewWithCount([3][]int{{3}, {4}, {9}}, 1, count); err == nil {
			t.Fatalf("accepted keep count %d", count)
		}
	}
}

func TestKeepCountEarlyDiscardBoundary(t *testing.T) {
	s, err := NewWithCount([3][]int{{3}, {4}, {9}}, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	apply(t, s, Event{Kind: NextGroup}, PrepareGroup)
	begin(t, s, 3)
	levels := [3]int{1, 1, 1}
	visitQueued(t, s, gold(0, "lock", levels), 2, EnsureDiscarded)
	apply(t, s, Event{Kind: MarkConfirmed, Confirmation: "discard"}, Advance)
	visitQueued(t, s, gold(1, "lock", levels), 1, Advance)
	visitQueued(t, s, gold(2, "lock", levels), 0, Advance)
	if end(t, s, 3) != NextCombination || s.Stats != (Stats{RemovedLocks: 1, AddedDiscards: 1}) {
		t.Fatalf("incorrect 111 retention at the quota boundary: %+v", s.Stats)
	}
}

func runWithKeepCount(t *testing.T, count int, items []testInput) *State {
	t.Helper()
	s, _ := runWithVisits(t, count, items)
	return s
}

type itemVisit struct {
	slot   int // 与界面列表一致，从 1 开始编号。
	intent string
}

// 每轮扫描都反转网格顺序，但保持每颗基质的身份不变。
// 原地标记后继续处理原队列，回访时只打开目标格。
func runWithVisits(t *testing.T, count int, items []testInput) (*State, []itemVisit) {
	t.Helper()
	s, err := NewWithCount([3][]int{{3}, {4}, {9}}, 1, count)
	if err != nil {
		t.Fatal(err)
	}
	apply(t, s, Event{Kind: NextGroup}, PrepareGroup)
	begin(t, s, len(items))
	order := make([]*testInput, len(items))
	for i := range items {
		order[i] = &items[i]
	}
	var visits []itemVisit
	const pageSize = 45
	visitCell := func(i, limit, remaining int) Decision {
		t.Helper()
		in := order[i]
		in.cell.Position = Position{i / 9, i % 9}
		ev := gridEvent(s, in.cell)
		ev.Grid.CumulativeGrid, ev.Grid.RemainingEligible = &limit, &remaining
		if in.cell.Equipped || in.cell.Quality != "flawless_gold" {
			return apply(t, s, ev, Advance)
		}
		apply(t, s, ev, OpenDetail)
		d := apply(t, s, detailEvent(*in), "")
		if len(items) > pageSize && s.Phase == Inventory && d.Intent != Advance {
			t.Fatalf("multi-page inventory issued %s at cell %d before ScanEnd", d.Intent, i+1)
		}
		visits = append(visits, itemVisit{i + 1, d.Intent})
		if d.Intent == Advance {
			return d
		}
		mark := map[string]string{EnsureLocked: "lock", EnsureDiscarded: "discard"}[d.Intent]
		if mark == "" || mark == in.cell.Mark {
			t.Fatalf("unexpected %s for %+v", d.Intent, in)
		}
		reject(t, s, Event{Kind: NextGroup})
		d = apply(t, s, Event{Kind: MarkConfirmed, Confirmation: mark}, "")
		if d.Thumb != mark {
			t.Fatalf("confirmation expects thumbnail %q, want %q", d.Thumb, mark)
		}
		in.cell.Mark = mark
		return d
	}
	for pass := 0; !s.GroupComplete; pass++ {
		if pass > len(items)+1 {
			t.Fatal("marking did not converge")
		}
		var d Decision
		for i := range order {
			if i > 0 && i%pageSize == 0 {
				page := pageEvent(s, false)
				page.Grid.CumulativeGrid = &i
				apply(t, s, page, Swipe)
			}
			limit := min(len(order), (i/pageSize+1)*pageSize)
			remaining := 0
			for _, later := range order[i+1 : limit] {
				if later.cell.Quality == "flawless_gold" && !later.cell.Equipped {
					remaining++
				}
			}
			d = visitCell(i, limit, remaining)
			if d.Intent != Advance || d.Revisit != nil {
				break
			}
		}
		if d.Intent == Advance && d.Revisit == nil {
			apply(t, s, pageEvent(s, true), StageEnd)
			d = apply(t, s, Event{Kind: ScanEnd}, "")
		}
		for n := 0; d.Revisit != nil; n++ {
			pos := *d.Revisit
			i := pos.Row*9 + pos.Col
			if d.Intent != Advance || len(order) > pageSize || n >= len(order) ||
				i < 0 || i >= len(order) || order[i].cell.Position != pos {
				t.Fatalf("invalid revisit of %+v after %v", pos, visits)
			}
			d = visitCell(i, len(order), 0)
		}
		if d.Intent != NextCombination {
			slices.Reverse(order)
			apply(t, s, Event{Kind: BeginScan, AtTop: d.Intent == ReturnTop}, Advance)
		}
	}
	apply(t, s, Event{Kind: NextGroup}, Finish)
	if s.CompletedGroups != 1 || s.CoveredGroups != 1 {
		t.Fatalf("expected one covered group, got %d/%d", s.CoveredGroups, s.CompletedGroups)
	}
	return s, visits
}

func TestKeepCountSixItemsEightVisits(t *testing.T) {
	// 盘点顺序与按强化消耗排列的入选顺序不同。
	items := make([]testInput, 6)
	for i, level := range []int{2, 1, 3, 1, 1, 1} {
		items[i] = gold(i, "none", [3]int{1, level, 1})
	}
	s, visits := runWithVisits(t, 2, items)
	want := []itemVisit{
		{1, Advance}, {2, EnsureDiscarded}, {3, Advance},
		{4, EnsureDiscarded}, {5, EnsureDiscarded}, {6, EnsureDiscarded},
		{1, EnsureLocked}, {3, EnsureLocked},
	}
	if !slices.Equal(visits, want) || s.Epoch != 1 || s.Stats != (Stats{AddedLocks: 2, AddedDiscards: 4}) {
		t.Fatalf("visits %v, epoch %d, changes %+v", visits, s.Epoch, s.Stats)
	}
	if len(s.Winners) != 2 || s.Winners[0].Cell.Position.Col != 2 || s.Winners[1].Cell.Position.Col != 0 {
		t.Fatalf("visit order changed the ranking: %+v", s.Winners)
	}

	// 如果 131 已锁定，只需回访 121。
	items[0].cell.Mark = "none"
	s, visits = runWithVisits(t, 2, items)
	if len(visits) != 7 || visits[6] != (itemVisit{1, EnsureLocked}) || s.Stats != (Stats{AddedLocks: 1}) {
		t.Fatalf("unnecessary visits %v or changes %+v", visits, s.Stats)
	}
	s, visits = runWithVisits(t, 2, items)
	if len(visits) != 6 || s.Stats != (Stats{}) {
		t.Fatalf("already sorted group: visits %v, changes %+v", visits, s.Stats)
	}
}

func TestKeepCountRevisitChecksCurrentItem(t *testing.T) {
	for _, changed := range []string{"position", "equipped", "quality", "thumbnail", "levels", "detail mark"} {
		t.Run(changed, func(t *testing.T) {
			s := testState(t)
			begin(t, s, 2)
			first := gold(0, "none", [3]int{1, 3, 1})
			visitQueued(t, s, first, 1, Advance)
			visitQueued(t, s, gold(1, "discard", [3]int{1, 2, 1}), 0, Advance)
			apply(t, s, pageEvent(s, true), StageEnd)
			d := apply(t, s, Event{Kind: ScanEnd}, Advance)
			if d.Revisit == nil || *d.Revisit != first.cell.Position {
				t.Fatalf("expected a revisit to the first cell, got %+v", d)
			}
			switch changed {
			case "position":
				first.cell.Position.Col = 1
			case "equipped":
				first.cell.Equipped = true
			case "quality":
				first.cell.Quality = "high_purity_purple"
			case "thumbnail":
				first.cell.Mark = "discard"
			case "levels":
				first.levels = [3]int{1, 2, 1}
			}
			ev := gridEvent(s, first.cell)
			remaining := 0
			ev.Grid.RemainingEligible = &remaining
			if changed == "levels" || changed == "detail mark" {
				apply(t, s, ev, OpenDetail)
				ev = detailEvent(first)
				if changed == "detail mark" {
					ev.DetailMark = "discard"
				}
			}
			d = apply(t, s, ev, StartScan)
			if d.Revisit != nil || s.Stats != (Stats{}) || s.Epoch != 2 || s.Total != 2 {
				t.Fatalf("did not restart safely in the same group: %+v, %+v", d, s)
			}
			reject(t, s, Event{Kind: MarkConfirmed, Confirmation: "lock"})
			reject(t, s, Event{Kind: NextGroup})
			apply(t, s, Event{Kind: BeginScan}, Advance)
		})
	}
}

func TestKeepCountRevisitIdenticalCopies(t *testing.T) {
	levels := [3]int{1, 3, 1}
	items := []testInput{
		gold(0, "none", levels), gold(1, "lock", levels), gold(2, "none", levels),
		{cell: Cell{Quality: "high_purity_purple", Mark: "none"}}, gold(4, "discard", [3]int{1, 2, 1}),
	}
	items[1].cell.Equipped = true
	s, visits := runWithVisits(t, 2, items)
	want := []itemVisit{{1, Advance}, {3, Advance}, {5, Advance}, {1, EnsureLocked}, {3, EnsureLocked}}
	if !slices.Equal(visits, want) || s.Stats != (Stats{AddedLocks: 2}) {
		t.Fatalf("expected only the two unequipped copies to be revisited: %v, %+v", visits, s.Stats)
	}
}

func TestMultiPageRestoresEarlierDiscardedCopy(t *testing.T) {
	// 两颗同分候选分处首页和末页。首颗虽已弃置，仍应按原盘点顺序入选。
	items := make([]testInput, 46)
	for i := range items {
		items[i].cell = Cell{Quality: "high_purity_purple", Mark: "none"}
	}
	items[0] = gold(0, "discard", [3]int{1, 1, 1})
	items[45] = gold(0, "none", [3]int{1, 1, 1})
	s := runWithKeepCount(t, 1, items)
	if items[0].cell.Mark != "lock" || items[45].cell.Mark != "discard" ||
		s.Stats != (Stats{AddedLocks: 1, ClearedDiscards: 1, AddedDiscards: 1}) {
		t.Fatalf("first=%s last=%s stats=%+v", items[0].cell.Mark, items[45].cell.Mark, s.Stats)
	}
}

func TestKeepCountAcrossPagesAndRescans(t *testing.T) {
	// 首页有一颗分数较低的已锁定基质。争夺第三个名额时，
	// 后出现的已锁定基质优先于先出现的同分未锁定基质。
	items := make([]testInput, 45)
	for i := range items {
		items[i].cell = Cell{Quality: "high_purity_purple", Mark: "none"}
	}
	items[0] = gold(0, "lock", [3]int{6, 6, 3})
	items[0].cell.Equipped = true
	items[1] = gold(1, "lock", [3]int{1, 2, 1})
	items[2] = gold(2, "none", [3]int{3, 1, 1})
	items[44] = gold(8, "discard", [3]int{1, 5, 1})
	items = append(items, gold(0, "none", [3]int{1, 4, 1}), gold(1, "lock", [3]int{1, 3, 1}))
	s := runWithKeepCount(t, 3, items)
	want := Stats{AddedLocks: 2, ClearedDiscards: 1, RemovedLocks: 1, AddedDiscards: 2}
	if s.Stats != want || len(s.Winners) != 3 {
		t.Fatalf("unexpected retained items or counters: %+v, %+v", s.Winners, s.Stats)
	}
	for i, mark := range map[int]string{0: "lock", 1: "discard", 2: "discard", 44: "lock", 45: "lock", 46: "lock"} {
		if items[i].cell.Mark != mark {
			t.Fatalf("item %d got %s, want %s", i, items[i].cell.Mark, mark)
		}
	}
	if again := runWithKeepCount(t, 3, items); again.Stats != (Stats{}) {
		t.Fatalf("repeat changed marks: %+v", again.Stats)
	}
}

func TestKeepCountIdenticalCopies(t *testing.T) {
	levels := [3]int{1, 3, 1}
	items := []testInput{gold(0, "lock", levels), gold(1, "lock", levels), gold(2, "lock", levels), gold(3, "lock", levels)}
	s := runWithKeepCount(t, 2, items)
	if len(s.Winners) != 2 || s.Stats != (Stats{RemovedLocks: 2, AddedDiscards: 2}) {
		t.Fatalf("wrong number of locked copies: %+v", s.Stats)
	}
	if again := runWithKeepCount(t, 2, items); again.Stats != (Stats{}) {
		t.Fatalf("repeat changed identical copies: %+v", again.Stats)
	}
	// 调高保留数量后应恢复此前弃置的副本，即使新上限超过基质总数也一样。
	s = runWithKeepCount(t, 5, items)
	if len(s.Winners) != 4 || s.Stats != (Stats{AddedLocks: 2, ClearedDiscards: 2}) {
		t.Fatalf("did not restore both copies: %+v", s.Stats)
	}
}

func TestKeepCount111ReservesLastEligibleCopies(t *testing.T) {
	levels := [3]int{1, 1, 1}
	items := []testInput{
		gold(0, "lock", levels), gold(1, "none", levels), gold(2, "discard", levels), gold(3, "discard", levels),
		gold(4, "lock", levels), {cell: Cell{Quality: "high_purity_purple", Mark: "none"}},
	}
	items[4].cell.Equipped = true
	s := runWithKeepCount(t, 2, items)
	for i, want := range []string{"discard", "discard", "lock", "lock", "lock", "none"} {
		if items[i].cell.Mark != want {
			t.Fatalf("item %d got %s, want %s", i, items[i].cell.Mark, want)
		}
	}
	if s.Stats != (Stats{AddedLocks: 2, RemovedLocks: 1, ClearedDiscards: 2, AddedDiscards: 2}) {
		t.Fatalf("incorrect 111 mark changes: %+v", s.Stats)
	}
	if again := runWithKeepCount(t, 2, items); again.Stats != (Stats{}) {
		t.Fatalf("repeat changed 111 marks: %+v", again.Stats)
	}
}

func TestEarlyLockAvoidsRevisits(t *testing.T) {
	items := []testInput{gold(0, "none", [3]int{1, 2, 1}), gold(1, "none", [3]int{1, 3, 1})}
	s, visits := runWithVisits(t, 2, items)
	if !slices.Equal(visits, []itemVisit{{1, EnsureLocked}, {2, EnsureLocked}}) || s.Stats.AddedLocks != 2 {
		t.Fatalf("expected two in-place locks: %v, %+v", visits, s.Stats)
	}
}

func TestReorderedPlanSurvivesPartialConfirmation(t *testing.T) {
	s := testState(t)
	begin(t, s, 2)
	first, second := gold(0, "none", [3]int{1, 3, 1}), gold(1, "none", [3]int{1, 2, 1})
	visitQueued(t, s, first, 1, Advance)
	visitQueued(t, s, second, 0, Advance)
	apply(t, s, pageEvent(s, true), StageEnd)
	apply(t, s, Event{Kind: ScanEnd}, Advance)
	visitQueued(t, s, first, 0, EnsureLocked)
	apply(t, s, Event{Kind: MarkConfirmed, Confirmation: "lock"}, Advance)
	// 已锁定的保留项移动到了待弃置项原来的位置。
	first.cell.Mark = "lock"
	first.cell.Position, second.cell.Position = second.cell.Position, first.cell.Position
	d := apply(t, s, gridEvent(s, first.cell), StartScan)
	if d.Reason != "revisit_grid_changed" || s.Epoch != 2 {
		t.Fatalf("unsafe revisit %+v", d)
	}
	reject(t, s, Event{Kind: MarkConfirmed, Confirmation: "discard"})
	apply(t, s, Event{Kind: BeginScan}, Advance)
	if visit(t, s, first) != Advance || visit(t, s, second) != EnsureDiscarded {
		t.Fatal("rescan failed to locate the planned surplus")
	}
	apply(t, s, Event{Kind: MarkConfirmed, Confirmation: "discard"}, NextCombination)
	if s.Stats != (Stats{AddedLocks: 1, AddedDiscards: 1}) {
		t.Fatalf("duplicated operations: %+v", s.Stats)
	}
}

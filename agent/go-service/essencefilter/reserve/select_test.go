package reserve

import (
	"slices"
	"testing"
)

func TestCumulativeCosts(t *testing.T) {
	for _, tt := range []struct {
		levels [3]int
		want   int
	}{
		{[3]int{1, 1, 1}, 0}, {[3]int{2, 1, 1}, 30}, {[3]int{3, 1, 1}, 90},
		{[3]int{4, 1, 1}, 210}, {[3]int{5, 1, 1}, 460}, {[3]int{6, 1, 1}, 910},
		{[3]int{1, 1, 2}, 120}, {[3]int{1, 1, 3}, 420}, {[3]int{1, 2, 3}, 450},
		{[3]int{6, 6, 3}, 2240},
	} {
		got, err := score(tt.levels)
		if err != nil || got != tt.want {
			t.Fatalf("score(%v) = %d, %v; want %d", tt.levels, got, err, tt.want)
		}
	}
	for _, levels := range [][3]int{{0, 1, 1}, {1, 7, 1}, {1, 1, 4}} {
		if _, err := score(levels); err == nil {
			t.Fatalf("invalid levels %v were accepted", levels)
		}
	}
}

func candidate(col int, levels [3]int, mark string) *Observation {
	return &Observation{Cell: Cell{Quality: "flawless_gold", Mark: mark, Position: Position{Col: col}}, Resolved: &Item{Levels: levels}}
}

func TestSelect(t *testing.T) {
	one, two, three := [3]int{1, 1, 1}, [3]int{1, 2, 1}, [3]int{1, 3, 1}
	for _, tt := range []struct {
		name          string
		levels        [][3]int
		marks         []string
		count         int
		keep, discard []int
	}{
		{"upgrade cost", [][3]int{two, one, three, one, one, one}, nil, 2, []int{2, 0}, []int{1, 3, 4, 5}},
		{"last copies", [][3]int{one, one, one, one}, nil, 2, []int{2, 3}, []int{0, 1}},
		{"locked 111", [][3]int{one, one, one}, []string{"lock", "discard", "discard"}, 1, []int{2}, []int{0, 1}},
		{"locked tie", [][3]int{{2, 1, 1}, two}, []string{"none", "lock"}, 1, []int{1}, []int{0}},
		{"short group", [][3]int{two, three}, nil, 3, []int{1, 0}, nil},
		{"empty", nil, nil, 1, nil, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var items []*Observation
			for i, levels := range tt.levels {
				mark := "none"
				if tt.marks != nil {
					mark = tt.marks[i]
				}
				items = append(items, candidate(i, levels, mark))
			}
			// 保留原指针顺序，另存格子和详情的值，避免原地修改也改变对照数据。
			before := slices.Clone(items)
			cells := make([]Cell, len(items))
			details := make([]Item, len(items))
			for i, item := range items {
				cells[i], details[i] = item.Cell, *item.Resolved
			}
			plan, err := Select(items, tt.count, true)
			if err != nil || !slices.Equal(items, before) {
				t.Fatalf("select mutated input or failed: %v", err)
			}
			for i, item := range items {
				if item.Cell != cells[i] || item.Resolved == nil || *item.Resolved != details[i] {
					t.Fatalf("Select modified input at index %d", i)
				}
			}
			columns := func(entries []*Observation) []int {
				var cols []int
				for _, item := range entries {
					cols = append(cols, item.Cell.Position.Col)
				}
				return cols
			}
			if got := columns(plan.Keep); !slices.Equal(got, tt.keep) {
				t.Fatalf("keep %v, want %v", got, tt.keep)
			}
			if got := columns(plan.Discard); !slices.Equal(got, tt.discard) {
				t.Fatalf("discard %v, want %v", got, tt.discard)
			}
		})
	}
}

func TestSelectExclusionsAndValidation(t *testing.T) {
	equipped := candidate(0, [3]int{6, 6, 3}, "lock")
	equipped.Cell.Equipped = true
	purple := &Observation{Cell: Cell{Quality: "high_purity_purple"}}
	a, b, c := candidate(1, [3]int{1, 2, 1}, "none"), candidate(2, [3]int{1, 3, 1}, "none"), candidate(3, [3]int{1, 1, 1}, "none")
	plan, err := Select([]*Observation{equipped, a, b, c, purple}, 1, true)
	if err != nil || !slices.Equal(plan.Keep, []*Observation{b}) || !slices.Equal(plan.Discard, []*Observation{a, c}) {
		t.Fatalf("wrong selection %+v, %v", plan, err)
	}
	if _, err := Select(nil, 0, true); err == nil {
		t.Fatal("accepted zero quota")
	}
	for _, invalid := range []*Observation{nil, {Cell: a.Cell}, candidate(0, [3]int{0, 1, 1}, "none")} {
		if _, err := Select([]*Observation{a, invalid}, 1, true); err == nil {
			t.Fatal("accepted invalid detail")
		}
	}
}

// 穷举四颗基质的强化状态与初始标记，共 6^4 种组合。
// 单屏提前操作应与原始输入的完整排名一致，多屏不允许任何提前操作。
func TestEarlyMarksAgreeWithSelection(t *testing.T) {
	for code := 0; code < 6*6*6*6; code++ {
		var items []*Observation
		for i, n := 0, code; i < 4; i, n = i+1, n/6 {
			items = append(items, candidate(i, [3]int{1, 1 + n%2, 1}, []string{"none", "lock", "discard"}[n%6/2]))
		}
		for keep := 1; keep <= 5; keep++ {
			plan, err := Select(items, keep, true)
			if err != nil {
				t.Fatal(err)
			}
			upgraded := 0
			for i, item := range items {
				remaining := len(items) - i - 1
				if canDiscardEarly(item.Resolved.Levels, remaining, upgraded, keep, false) ||
					canLockEarly(items[:i], item, remaining, keep, false) {
					t.Fatalf("multi-page early mark: case %d, keep %d, item %d", code, keep, i)
				}
				discard := canDiscardEarly(item.Resolved.Levels, remaining, upgraded, keep, true)
				lock := canLockEarly(items[:i], item, remaining, keep, true)
				winner := slices.Contains(plan.Keep, item)
				if discard && winner || lock && !winner {
					t.Fatalf("case %d, keep %d, item %d: lock=%v discard=%v winner=%v", code, keep, i, lock, discard, winner)
				}
				if item.Score() > 0 {
					upgraded++
				}
			}
		}
	}
}

func TestEarlyMarksNeedEvidence(t *testing.T) {
	item := candidate(0, [3]int{1, 1, 1}, "none")
	if canDiscardEarly(item.Resolved.Levels, -1, 4, 2, true) || canLockEarly(nil, item, -1, 2, true) {
		t.Fatal("missing count authorized a change")
	}
}

func TestMultiPageWaitsForSelection(t *testing.T) {
	one := [3]int{1, 1, 1}
	// 多屏同分时靠前的 111 入选，不能仅因后面还有两颗就提前弃置。
	a, b := candidate(0, [3]int{1, 2, 1}, "none"), candidate(1, one, "none")
	items := []*Observation{a, b, candidate(2, one, "none"), candidate(3, one, "none")}
	plan, err := Select(items, 2, false)
	if err != nil || !slices.Equal(plan.Keep, []*Observation{a, b}) {
		t.Fatalf("expected 121 and the first 111 to win, err=%v", err)
	}
	if canDiscardEarly(one, 2, 1, 2, false) {
		t.Error("early discard would remove the first 111")
	}

	// 已弃置的副本仍可入选。即使已读到末页最后一格，也要等盘点完成再锁定。
	first, last := candidate(0, one, "discard"), candidate(1, one, "none")
	items = []*Observation{first, last}
	plan, err = Select(items, 1, false)
	if err != nil || !slices.Equal(plan.Keep, []*Observation{first}) {
		t.Fatalf("expected the discarded first copy to win, err=%v", err)
	}
	if canLockEarly(items[:1], last, 0, 1, false) {
		t.Error("early lock would give the last copy priority")
	}
}

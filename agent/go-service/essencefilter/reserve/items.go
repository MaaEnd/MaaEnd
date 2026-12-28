package reserve

import "fmt"

// 标记变化可能导致网格重排，因此匹配时排除坐标。重扫时特征相同的副本可以互换。
type fingerprint struct {
	Quality  string
	Equipped bool
	Mark     string
	Item
}

func (o *Observation) fingerprint() fingerprint {
	k := fingerprint{Quality: o.Cell.Quality, Equipped: o.Cell.Equipped, Mark: o.Cell.Mark}
	if o.Resolved != nil {
		k.Item = *o.Resolved
	}
	return k
}

func (s *State) observeGrid(g *Grid) (Decision, error) {
	if _, busy := s.CurrentCell(); !s.Started || busy || s.ReachedEnd && !s.revisiting() {
		return Decision{}, fmt.Errorf("unexpected grid observation in phase %s", s.Phase)
	}
	if g == nil || !g.Success || g.SelectedRow == nil || g.SelectedCol == nil || g.CumulativeGrid == nil || g.ScanEpoch == nil {
		return Decision{}, fmt.Errorf("missing or unsuccessful grid result")
	}
	// 新组合和同组重扫都可能再次出现相同坐标。先校验轮次，避免把旧结果交给当前计划。
	if *g.ScanEpoch != s.Epoch {
		return Decision{}, fmt.Errorf("grid epoch changed: expected %d, got %d", s.Epoch, *g.ScanEpoch)
	}
	if s.revisiting() {
		return s.observeRevisit(g), nil
	}
	if *g.CumulativeGrid < s.Cumulative || *g.CumulativeGrid > s.Total {
		return Decision{}, fmt.Errorf("grid count %d outside [%d, %d]", *g.CumulativeGrid, s.Cumulative, s.Total)
	}
	if g.Columns <= 0 || s.Columns != 0 && g.Columns != s.Columns {
		return Decision{}, fmt.Errorf("invalid grid column count %d, previous %d", g.Columns, s.Columns)
	}
	s.Cumulative, s.ReachedEnd, s.Columns = *g.CumulativeGrid, g.ReachedEnd, g.Columns
	row, col := *g.SelectedRow, *g.SelectedCol
	if row == -1 && col == -1 {
		if g.ReachedEnd {
			return Decision{Intent: StageEnd, Reason: "grid_exhausted"}, nil
		}
		s.swipes++
		s.singlePage = false
		return Decision{Intent: Swipe, Reason: "page_exhausted"}, nil
	}
	if row < 0 || col < 0 || col >= g.Columns || g.ReachedEnd || g.SelectedEquipped == nil ||
		(g.SelectedQuality != "flawless_gold" && g.SelectedQuality != "high_purity_purple") ||
		(g.SelectedThumb != "none" && g.SelectedThumb != "lock" && g.SelectedThumb != "discard") {
		return Decision{}, fmt.Errorf("invalid reserve cell at row %d column %d", row, col)
	}
	position := Position{Row: row, Col: col}
	if s.Seen[position] || len(s.Seen) >= s.Total {
		return Decision{}, fmt.Errorf("grid cell %+v was dispatched twice or exceeds count", position)
	}
	s.remainingEligible = -1
	// 只有首格就能确认整组已在当前页，才启用单屏优化。翻到末页时累计数也会等于总数。
	if len(s.Seen) == 0 && s.Phase == Inventory {
		s.singlePage = s.Cumulative == s.Total && s.swipes == 0
	}
	if g.RemainingEligible != nil {
		if *g.RemainingEligible < 0 || *g.RemainingEligible > s.Cumulative-len(s.Seen)-1 {
			return Decision{}, fmt.Errorf("invalid remaining eligible count %d at %+v", *g.RemainingEligible, position)
		}
		s.remainingEligible = *g.RemainingEligible
	} else {
		s.singlePage = false
	}
	s.Pending = &Cell{Position: position, Mark: g.SelectedThumb, Quality: g.SelectedQuality, Equipped: *g.SelectedEquipped}
	// 每次完整扫描都要计数并核对被排除的格子，否则无法确认是否漏扫。
	if !s.Pending.eligible() {
		return s.visit(nil)
	}
	return Decision{Intent: OpenDetail, Reason: "eligible_cell"}, nil
}

func (s *State) visit(detail *Item) (Decision, error) {
	cell := *s.Pending
	item := &Observation{Cell: cell, Resolved: detail}
	if detail != nil {
		// 重排只会改变位置。同组内出现其他词条组合，说明当前筛选结果已不可信，不能靠重扫继续。
		if detail.SkillIDs != s.CombinationIDs() {
			return Decision{}, fmt.Errorf("filter combination %v yielded %v", s.CombinationIDs(), detail.SkillIDs)
		}
		if _, err := score(detail.Levels); err != nil {
			return Decision{}, err
		}
	}
	key := item.fingerprint()
	if s.revisiting() {
		if key != s.changes[0].item.fingerprint() || s.ExpectedItems[key] == 0 {
			return s.rescan("revisit_detail_changed"), nil
		}
		s.Pending = nil
		return s.requestMark(item, s.changes[0].mark), nil
	}
	// 相同特征的副本可能有多颗，必须按数量核对。当前格尚未计入 Observed，
	// 若此前已见数量达到预期，再遇到一颗就意味着成员或标记发生了变化。
	if s.Phase != Inventory && s.Observed[key] >= s.ExpectedItems[key] {
		return Decision{}, fmt.Errorf("group membership or mark changed at %+v", cell.Position)
	}
	s.Observed[key]++
	s.Seen[cell.Position], s.Pending = true, nil
	if s.Phase == Inventory {
		s.Items = append(s.Items, item)
	}
	if detail == nil {
		return Decision{Intent: Advance, Reason: "excluded_cell"}, nil
	}
	if s.Phase != Inventory {
		// 重排后，标记相同且其他特征一致的副本可以互换。
		target := s.changes[0]
		if key == target.item.fingerprint() {
			return s.requestMark(item, target.mark), nil
		}
		return Decision{Intent: Advance, Reason: "locating_target"}, nil
	}
	if item.Score() > 0 {
		s.upgraded++
	}
	if cell.Mark != "discard" && canDiscardEarly(detail.Levels, s.remainingEligible, s.upgraded, s.KeepCount, s.singlePage) {
		return s.requestMark(item, "discard"), nil
	}
	// remainingEligible 只覆盖本页队列。全部格子都已被扫描器发现后，
	// 它才包含所有尚未查看的候选，足以判断当前项能否提前锁定。
	if s.Cumulative == s.Total && canLockEarly(s.Items[:len(s.Items)-1], item, s.remainingEligible, s.KeepCount, s.singlePage) {
		return s.requestMark(item, "lock"), nil
	}
	return Decision{Intent: Advance, Reason: "inventoried"}, nil
}

func (s *State) requestMark(item *Observation, mark string) Decision {
	s.confirming = change{item, mark}
	basis := &MarkBasis{Score: item.Score(), KeepCount: s.KeepCount}
	d := Decision{Intent: EnsureDiscarded, Reason: "surplus_gold", Basis: basis}
	if mark == "lock" {
		d.Intent, d.Reason = EnsureLocked, "protect_winner"
	}
	if s.Phase == Inventory {
		remaining := s.remainingEligible
		basis.Remaining, basis.Upgraded = &remaining, s.upgraded
		d.Reason = "early_surplus_111"
		if mark == "lock" {
			d.Reason = "protect_final_winner"
		}
	} else {
		cutoff := s.Winners[len(s.Winners)-1].Score()
		basis.Cutoff = &cutoff
	}
	return d
}

func (s *State) confirm(mark string) (Decision, error) {
	item := s.confirming.item
	if item == nil || mark != s.confirming.mark {
		return Decision{}, fmt.Errorf("unexpected reserve confirmation %q, expected %q", mark, s.confirming.mark)
	}
	// 一次点击可能同时清除相反的标记。
	if mark == "lock" {
		s.Stats.AddedLocks++
		if item.Cell.Mark == "discard" {
			s.Stats.ClearedDiscards++
		}
	} else {
		s.Stats.AddedDiscards++
		if item.Cell.Mark == "lock" {
			s.Stats.RemovedLocks++
		}
	}
	s.confirming = change{}
	if s.Phase == Inventory {
		updateMark(s.Observed, item, mark)
		return Decision{Intent: Advance, Reason: mark + "_confirmed", Thumb: mark}, nil
	}
	// 回访或重扫得到的是新记录。确认后同步更新副本计数和原计划中的标记，再移除队首。
	updateMark(s.ExpectedItems, item, mark)
	s.changes[0].item.Cell.Mark = mark
	s.changes = s.changes[1:]
	d := s.nextMark()
	d.Thumb = mark
	return d, nil
}

func updateMark(counts map[fingerprint]int, item *Observation, mark string) {
	oldKey := item.fingerprint()
	counts[oldKey]--
	if counts[oldKey] == 0 {
		delete(counts, oldKey)
	}
	item.Cell.Mark = mark
	counts[item.fingerprint()]++
}

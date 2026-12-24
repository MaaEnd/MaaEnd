package reserve

import "fmt"

// Position identifies a grid cell within one scan epoch.
type Position struct {
	Row int `json:"row"`
	Col int `json:"col"`
}

// Cell holds the attributes that are visible before opening the detail panel.
type Cell struct {
	Position Position
	Mark     string
	Quality  string
	Equipped bool
}

// Observation joins a scanned cell with its detail, if eligible for marking.
type Observation struct {
	Cell     Cell
	Resolved *Item
	Score    int
}

// Positions are intentionally excluded. Marking an item can reorder the grid,
// and identical copies are interchangeable across scans.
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

// score measures the cumulative material invested in upgrading each skill.
func score(levels [3]int) (int, error) {
	attributeCosts := [...]int{0, 30, 90, 210, 460, 910}
	seriesCosts := [...]int{0, 120, 420}
	if levels[0] < 1 || levels[0] > len(attributeCosts) || levels[1] < 1 || levels[1] > len(attributeCosts) ||
		levels[2] < 1 || levels[2] > len(seriesCosts) {
		return 0, fmt.Errorf("invalid reserve levels %v", levels)
	}
	return attributeCosts[levels[0]-1] + attributeCosts[levels[1]-1] + seriesCosts[levels[2]-1], nil
}

func better(candidate, previous *Observation) bool {
	if previous == nil || candidate.Score != previous.Score {
		return previous == nil || candidate.Score > previous.Score
	}
	if (candidate.Cell.Mark == "lock") != (previous.Cell.Mark == "lock") {
		return candidate.Cell.Mark == "lock"
	}
	return candidate.Cell.Position.Row < previous.Cell.Position.Row ||
		candidate.Cell.Position.Row == previous.Cell.Position.Row && candidate.Cell.Position.Col < previous.Cell.Position.Col
}

func (s *State) observeGrid(g *Grid) (Decision, error) {
	if !s.Started || s.Current != nil || s.Pending != nil || s.ReachedEnd && len(s.revisits) == 0 {
		return Decision{}, fmt.Errorf("unexpected grid observation in phase %s", s.Phase)
	}
	if g == nil || !g.Success || g.SelectedRow == nil || g.SelectedCol == nil || g.CumulativeGrid == nil || g.ScanEpoch == nil {
		return Decision{}, fmt.Errorf("missing or unsuccessful grid result")
	}
	if *g.ScanEpoch != s.Epoch {
		return Decision{}, fmt.Errorf("grid epoch changed: expected %d, got %d", s.Epoch, *g.ScanEpoch)
	}
	if len(s.revisits) != 0 {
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
	if len(s.Seen) == 0 && s.Phase == Inventory {
		s.singlePage = !s.twoStepMarks && !s.fullRescan && s.Cumulative == s.Total && s.swipes == 0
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
	// Excluded cells must still be counted and checked in every complete scan.
	if s.Pending.Quality != "flawless_gold" || s.Pending.Equipped {
		return s.visit(nil)
	}
	return Decision{Intent: OpenDetail, Reason: "eligible_cell"}, nil
}

func (s *State) visit(detail *Item) (Decision, error) {
	cell := *s.Pending
	item := &Observation{Cell: cell, Resolved: detail}
	if detail != nil {
		if detail.SkillIDs != s.CombinationIDs() {
			return Decision{}, fmt.Errorf("filter combination %v yielded %v", s.CombinationIDs(), detail.SkillIDs)
		}
		cost, err := score(detail.Levels)
		if err != nil {
			return Decision{}, err
		}
		item.Score = cost
	}
	k := item.fingerprint()
	if len(s.revisits) != 0 {
		return s.checkRevisit(item), nil
	}
	if s.Phase != Inventory && s.Observed[k] >= s.ExpectedItems[k] {
		return Decision{}, fmt.Errorf("group membership or mark changed at %+v", cell.Position)
	}
	s.Observed[k]++
	s.Seen[cell.Position], s.Pending = true, nil
	if s.Phase == Inventory {
		s.Items = append(s.Items, item)
		if item.Score > 0 {
			s.upgraded++
		}
	}
	if detail == nil {
		if cell.Equipped {
			return Decision{Intent: Advance, Reason: "equipped"}, nil
		}
		return Decision{Intent: Advance, Reason: "not_flawless"}, nil
	}
	if s.Phase == Inventory {
		return s.inventoryDecision(item), nil
	}
	if s.Phase == Lock {
		if k != s.toLock[0].fingerprint() {
			return Decision{Intent: Advance, Reason: "locating_winner"}, nil
		}
		if s.twoStepMarks && cell.Mark == "discard" {
			s.Current, s.Expected = item, "clear_discard"
			return Decision{Intent: ClearDiscard, Reason: "winner_discarded"}, nil
		}
		s.Current, s.Expected = item, "lock"
		return Decision{Intent: EnsureLocked, Reason: "protect_winner"}, nil
	}
	// Identical copies are interchangeable. Claim only the selected number.
	if cell.Mark == "lock" && s.Observed[k] <= s.keepByLevel[detail.Levels] {
		s.winnersObserved++
		return Decision{Intent: Advance, Reason: "keep_locked_winner"}, nil
	}
	if s.twoStepMarks && cell.Mark == "lock" {
		s.Current, s.Expected = item, "unlock"
		return Decision{Intent: EnsureUnlocked, Reason: "extra_lock"}, nil
	}
	if s.needsDiscard(k) {
		s.Current, s.Expected = item, "discard"
		reason := "surplus_gold"
		if s.onlyUnupgraded {
			reason = "surplus_111"
		}
		return Decision{Intent: EnsureDiscarded, Reason: reason}, nil
	}
	return Decision{Intent: Advance, Reason: "no_mark_change"}, nil
}

// A zero-cost item can be discarded only when enough eligible candidates
// remain. Purple and equipped cells cannot fill any of the reserved slots.
func (s *State) inventoryDecision(item *Observation) Decision {
	next := Decision{Intent: Advance, Reason: "inventoried"}
	if s.twoStepMarks || s.remainingEligible < 0 {
		return next
	}
	// An upgraded item already seen is strictly better than any 1/1/1.
	// Combine that evidence with later candidates, including on the last cell.
	if s.remainingEligible >= s.KeepCount || s.singlePage && item.Score == 0 && s.upgraded+s.remainingEligible >= s.KeepCount {
		if item.Resolved.Levels == [3]int{1, 1, 1} && item.Cell.Mark != "discard" {
			s.Current, s.Expected = item, "discard"
			return Decision{Intent: EnsureDiscarded, Reason: "early_surplus_111"}
		}
		return next
	}
	// On the final page, assume every unseen candidate will outrank this
	// one. If a slot is still guaranteed, lock it without reopening its detail.
	if s.Cumulative != s.Total || item.Cell.Mark == "lock" {
		return next
	}
	slots := s.KeepCount - s.remainingEligible
	for _, previous := range s.Items[:len(s.Items)-1] {
		if previous.Resolved == nil || previous.Score == 0 && previous.Cell.Mark == "discard" {
			continue
		}
		if better(previous, item) {
			slots--
			if slots == 0 {
				return next
			}
		}
	}
	s.Current, s.Expected = item, "lock"
	return Decision{Intent: EnsureLocked, Reason: "protect_final_winner"}
}

func (s *State) needsDiscard(k fingerprint) bool {
	return !k.Equipped && k.Quality == "flawless_gold" && (k.Mark == "none" || !s.twoStepMarks && k.Mark == "lock") &&
		(!s.onlyUnupgraded || k.Levels == [3]int{1, 1, 1})
}

func (s *State) confirm(kind string) (Decision, error) {
	item := s.Current
	if item == nil || kind != s.Expected {
		return Decision{}, fmt.Errorf("unexpected reserve confirmation %q, expected %q", kind, s.Expected)
	}
	// Count both sides of a mutually exclusive change after verifying the
	// detail panel, even when the game performed it in a single click.
	mark := kind
	switch kind {
	case "clear_discard":
		mark = "none"
		s.Stats.ClearedDiscards++
	case "lock":
		if item.Cell.Mark == "discard" {
			s.Stats.ClearedDiscards++
		}
		if item.Cell.Mark != "lock" {
			s.Stats.AddedLocks++
		}
	case "unlock":
		mark = "none"
		s.Stats.RemovedLocks++
	case "discard":
		if item.Cell.Mark == "lock" {
			s.Stats.RemovedLocks++
		}
		s.Stats.AddedDiscards++
	default:
		return Decision{}, fmt.Errorf("unknown reserve confirmation %q", kind)
	}
	if s.Phase == Inventory {
		// The adapter verifies the thumbnail at this position before it can
		// resume the queue. The full expected set is built only at scan end.
		updateMark(s.Observed, item, mark)
		s.Current, s.Expected = nil, ""
		return Decision{Intent: Advance, Reason: kind + "_confirmed", Thumb: mark}, nil
	}
	updateMark(s.ExpectedItems, item, mark)
	if len(s.revisits) != 0 {
		s.revisits[0].Cell.Mark = mark
		s.revisits = s.revisits[1:]
		s.Current, s.Expected = nil, ""
	}
	if kind == "clear_discard" || kind == "lock" {
		s.toLock[0].Cell.Mark = mark
		if kind == "lock" {
			s.toLock = s.toLock[1:]
			if len(s.toLock) == 0 {
				s.Phase = Cleanup
			}
		}
	}
	// A successful detail confirmation updates the remaining work immediately.
	// A final verification pass is unnecessary when every mark is accounted for.
	if s.legacy == nil && s.Phase == Cleanup && !s.needsCleanup() {
		s.finishGroup()
		return Decision{Intent: NextCombination, Reason: "marks_verified", Thumb: item.Cell.Mark}, nil
	}
	d := s.nextMark(kind + "_confirmed")
	d.Thumb = item.Cell.Mark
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

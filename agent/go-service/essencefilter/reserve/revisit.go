package reserve

// planRevisits preserves inventory order within each operation. Protect every
// selected copy before cleaning up surplus items. Items marked in place and
// items already in their target state require no further detail clicks.
func (s *State) planRevisits() {
	keep := make(map[*Observation]bool, len(s.Winners))
	for _, item := range s.Winners {
		keep[item] = true
	}
	s.toLock = nil
	var surplus []*Observation
	for _, item := range s.Items {
		if item.Resolved == nil {
			continue
		}
		if keep[item] {
			if item.Cell.Mark != "lock" {
				s.toLock = append(s.toLock, item)
			}
		} else if item.Cell.Mark != "discard" {
			surplus = append(surplus, item)
		}
	}
	s.revisits = append(s.revisits, s.toLock...)
	s.revisits = append(s.revisits, surplus...)
}

// nextMark asks recognition to inspect the saved cell on a fresh frame.
// Scrolled lists have no stable screen position and need a normal rescan.
func (s *State) nextMark(reason string) Decision {
	if len(s.revisits) == 0 {
		return s.rescan(reason)
	}
	pos := s.revisits[0].Cell.Position
	return Decision{Intent: Advance, Reason: reason, Revisit: &pos}
}

// ReusesPage reports whether another action will rely on the current layout.
func (s *State) ReusesPage() bool {
	return s.Phase == Inventory || len(s.revisits) != 0
}

func (s *State) observeRevisit(g *Grid) Decision {
	cell := s.revisits[0].Cell
	if g.ReachedEnd || *g.CumulativeGrid != s.Total || g.Columns != s.Columns ||
		*g.SelectedRow != cell.Position.Row || *g.SelectedCol != cell.Position.Col ||
		g.SelectedEquipped == nil || *g.SelectedEquipped || g.SelectedQuality != "flawless_gold" ||
		g.SelectedThumb != cell.Mark {
		return s.rescan("revisit_grid_changed")
	}
	s.Pending = &cell
	return Decision{Intent: OpenDetail, Reason: "revisit_candidate"}
}

// Coordinates only authorize reading the detail. A changed level or mark
// invalidates the remaining coordinates before any button can be pressed.
func (s *State) checkRevisit(item *Observation) Decision {
	key := item.fingerprint()
	if key != s.revisits[0].fingerprint() || s.ExpectedItems[key] == 0 {
		return s.rescan("revisit_detail_changed")
	}
	s.Pending, s.Current = nil, item
	if s.Phase == Lock {
		s.Expected = "lock"
		return Decision{Intent: EnsureLocked, Reason: "protect_winner"}
	}
	s.Expected = "discard"
	return Decision{Intent: EnsureDiscarded, Reason: "surplus_gold"}
}

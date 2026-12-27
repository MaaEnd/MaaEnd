package reserve

import "fmt"

// NewReplay restores the recorded traversal order and confirmation rules.
// Versions 1 and 2 changed series first. Only version 1 rechecked the
// filter after scanning and relied on thumbnail-only mark observations.
func NewReplay(pools [3][]int, version string) (*State, error) {
	return NewReplayFrom(pools, version, 1)
}

// NewReplayFrom restores both the starting group and the recorded mark rules.
func NewReplayFrom(pools [3][]int, version string, start int) (*State, error) {
	return NewReplayWithCount(pools, version, start, 1)
}

// NewReplayWithCount rejects retroactive changes to the old single-item rule.
func NewReplayWithCount(pools [3][]int, version string, start, keepCount int) (*State, error) {
	if version == RuleVersion {
		return NewWithCount(pools, start, keepCount)
	}
	if version == "6" {
		s, err := NewWithCount(pools, start, keepCount)
		if err == nil {
			s.fullRescan = true
		}
		return s, err
	}
	if keepCount != 1 {
		return nil, fmt.Errorf("reserve rule version %q requires keeping one item", version)
	}
	if version == "5" {
		return NewReplayWithCount(pools, "6", start, 1)
	}
	if start != 1 {
		return nil, fmt.Errorf("reserve rule version %q requires starting at group 1", version)
	}
	if version == "4" || version == "3" {
		s, err := New(pools)
		if err != nil {
			return nil, err
		}
		s.onlyUnupgraded = version == "3"
		s.twoStepMarks = true
		return s, nil
	}
	s, err := initialState(pools)
	if err != nil {
		return nil, err
	}
	switch version {
	case "1":
		s.legacy = &legacyReplay{}
	case "2":
	default:
		return nil, fmt.Errorf("unsupported reserve rule version %q", version)
	}
	s.resetPerGroup = true
	s.onlyUnupgraded = true
	s.twoStepMarks = true
	for _, ability := range pools[0] {
		for _, attribute := range pools[1] {
			for _, series := range pools[2] {
				s.Combinations = append(s.Combinations, [3]int{ability, attribute, series})
			}
		}
	}
	return s, nil
}

type legacyReplay struct{ awaitingEnd, needsFilter bool }

func (l *legacyReplay) apply(s *State, e Event) (Decision, error, bool) {
	switch e.Kind {
	case FilterConfirmed:
		if !l.awaitingEnd && !l.needsFilter {
			return Decision{}, nil, false
		}
		if e.Slot < 1 || e.Slot > 3 || s.GroupComplete || s.Complete {
			return Decision{}, fmt.Errorf("unexpected filter confirmation for slot %d", e.Slot), true
		}
		s.FilterConfirmed[e.Slot-1] = true
		return Decision{Intent: Continue, Reason: "slot_confirmed"}, nil, true
	case "end_count":
		if !l.awaitingEnd || e.Total != s.Total {
			return Decision{}, fmt.Errorf("filter count at end changed: expected %d, got %d", s.Total, e.Total), true
		}
		if s.FilterConfirmed != [3]bool{true, true, true} {
			return Decision{}, fmt.Errorf("filter selection was not reconfirmed after %s scan", s.Phase), true
		}
		d, err := s.finishPhase()
		return d, err, true
	}
	return Decision{}, nil, false
}

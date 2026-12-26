package reserve

import (
	"fmt"
	"sort"
)

// Inventory can mark a proven surplus 1/1/1 or protect a final winner in place.
// Lock and Cleanup handle the remaining changes after a complete inventory.
const (
	Inventory = "inventory"
	Lock      = "lock"
	Cleanup   = "cleanup"
)

// Stats counts confirmed changes, excluding items already in the target state.
type Stats struct {
	AddedLocks      int `json:"added_locks"`
	RemovedLocks    int `json:"removed_locks"`
	ClearedDiscards int `json:"cleared_discards"`
	AddedDiscards   int `json:"added_discards"`
}

// State retains only the current group's observations and run-wide counters.
// Treat its fields as read-only. Apply is the entry point for all transitions.
type State struct {
	Combinations    [][3]int
	StartGroup      int // One-based global group number, inclusive.
	KeepCount       int // Maximum unequipped gold copies to keep per group.
	Combination     int
	CompletedGroups int
	CoveredGroups   int
	GroupComplete   bool
	Complete        bool
	Stats           Stats

	Phase           string
	Total           int
	FilterConfirmed [3]bool
	Items           []*Observation
	Winners         []*Observation // Ranked by upgrade cost, lock and position.
	Winner          *Observation   // Highest ranked item for single-item replay.
	ExpectedItems   map[fingerprint]int
	toLock          []*Observation
	keepByLevel     map[[3]int]int
	revisits        []*Observation // Remaining marks on the same verified page.
	singlePage      bool
	upgraded        int // Previously inventoried eligible items above 1/1/1.

	Epoch             int
	Observed          map[fingerprint]int
	Seen              map[Position]bool
	Pending           *Cell
	Current           *Observation
	Expected          string
	winnersObserved   int
	Cumulative        int
	Columns           int
	swipes            int
	returning         bool
	backBudget        int
	Started           bool
	ReachedEnd        bool
	remainingEligible int  // -1 if the scanner did not provide a count.
	resetPerGroup     bool // Versions 1 and 2 rebuilt all three filters for every group.
	onlyUnupgraded    bool // Versions 1 through 3 only discarded surplus 1/1/1 items.
	twoStepMarks      bool // Versions 1 through 4 cleared the opposite mark first.
	fullRescan        bool // Versions 5 and 6 still located winners by full scans.
	legacy            *legacyReplay
}

// New starts before the first group. Vary the topmost filter first so the
// lower categories only need to be visited when their selection changes.
func New(pools [3][]int) (*State, error) {
	return NewFrom(pools, 1)
}

// NewFrom preserves global group numbers even when skipping a prefix.
func NewFrom(pools [3][]int, start int) (*State, error) {
	return NewWithCount(pools, start, 1)
}

// NewWithCount applies one common retention limit to every selected group.
func NewWithCount(pools [3][]int, start, keepCount int) (*State, error) {
	if keepCount < 1 {
		return nil, fmt.Errorf("invalid reserve keep count %d", keepCount)
	}
	s, err := initialState(pools)
	if err != nil {
		return nil, err
	}
	for _, series := range pools[2] {
		for _, attribute := range pools[1] {
			for _, ability := range pools[0] {
				s.Combinations = append(s.Combinations, [3]int{ability, attribute, series})
			}
		}
	}
	if start < 1 || start > len(s.Combinations) {
		return nil, fmt.Errorf("start group %d outside [1, %d]", start, len(s.Combinations))
	}
	s.StartGroup, s.KeepCount = start, keepCount
	return s, nil
}

// TotalGroups excludes the skipped prefix from this run's counters.
func (s *State) TotalGroups() int {
	return len(s.Combinations) - s.StartGroup + 1
}

func initialState(pools [3][]int) (*State, error) {
	for slot, entries := range pools {
		if len(entries) == 0 {
			return nil, fmt.Errorf("skill pool %d is empty", slot+1)
		}
		ids := make(map[int]bool)
		for _, id := range entries {
			if id <= 0 || ids[id] {
				return nil, fmt.Errorf("invalid or duplicate ID %d in skill pool %d", id, slot+1)
			}
			ids[id] = true
		}
	}
	return &State{StartGroup: 1, KeepCount: 1, Combination: -1, Total: -1}, nil
}

// CombinationIDs returns zeroes when no group is active.
func (s *State) CombinationIDs() [3]int {
	if s.Combination < 0 || s.Combination >= len(s.Combinations) {
		return [3]int{}
	}
	return s.Combinations[s.Combination]
}

func (s *State) nextGroup() (Decision, error) {
	if s.Complete || s.Combination >= 0 && !s.GroupComplete {
		return Decision{}, fmt.Errorf("cannot advance unfinished reserve combination")
	}
	// NextGroup follows a verified inventory or a confirmed empty result.
	if s.Combination >= 0 {
		s.CompletedGroups++
		if len(s.Winners) > 0 {
			s.CoveredGroups++
		}
	}
	s.Combination = s.StartGroup - 1 + s.CompletedGroups
	if s.Combination == len(s.Combinations) {
		s.Complete = true
		return Decision{Intent: Finish, Reason: "all_groups_complete"}, nil
	}
	s.GroupComplete, s.Total, s.Phase = false, -1, Inventory
	s.Items, s.Winner = nil, nil
	s.Winners, s.toLock, s.keepByLevel = nil, nil, nil
	s.ExpectedItems = make(map[fingerprint]int)
	s.resetScan()
	if !s.resetPerGroup && s.CompletedGroups > 0 {
		previous := s.Combinations[s.Combination-1]
		for slot, id := range s.CombinationIDs() {
			s.FilterConfirmed[slot] = id == previous[slot]
		}
	}
	return Decision{Intent: PrepareGroup, Reason: "new_combination"}, nil
}

func (s *State) checkCount(total int) (Decision, error) {
	if total < 0 || s.Total >= 0 && s.legacy == nil || s.Complete || s.GroupComplete || s.Started || s.Combination < 0 || s.FilterConfirmed != [3]bool{true, true, true} {
		return Decision{}, fmt.Errorf("unexpected or unconfirmed filter count %d in phase %s", total, s.Phase)
	}
	if s.Total < 0 {
		s.Total = total
	} else if total != s.Total {
		return Decision{}, fmt.Errorf("filter count changed: expected %d, got %d", s.Total, total)
	}
	if total == 0 {
		s.finishGroup()
		if !s.resetPerGroup && s.Combination+1 < len(s.Combinations) {
			return Decision{Intent: NextEmptyCombination, Reason: "empty_combination"}, nil
		}
		return Decision{Intent: CloseEmptyFilter, Reason: "empty_combination"}, nil
	}
	if s.legacy != nil {
		s.legacy.needsFilter = false
	}
	return Decision{Intent: StartScan, Reason: "filter_count_confirmed"}, nil
}

func (s *State) beginScan(atTop bool) (Decision, error) {
	if s.Total <= 0 || s.Started || s.Complete || s.GroupComplete || s.returning != atTop || s.legacy != nil && s.legacy.needsFilter {
		return Decision{}, fmt.Errorf("cannot start %s scan with count %d", s.Phase, s.Total)
	}
	// Reuse the count and selected combination until the entire group is done.
	s.returning, s.backBudget = false, 0
	s.Started, s.FilterConfirmed = true, [3]bool{}
	return Decision{Intent: Advance, Reason: "scan_started"}, nil
}

func (s *State) scanEnd() (Decision, error) {
	if !s.Started || !s.ReachedEnd || s.Current != nil || s.Pending != nil || len(s.revisits) != 0 ||
		s.Cumulative != s.Total || len(s.Seen) != s.Total {
		return Decision{}, fmt.Errorf("incomplete %s scan: inventoried %d, tracked %d, expected %d", s.Phase, len(s.Seen), s.Cumulative, s.Total)
	}
	if s.Phase != Inventory {
		for key, count := range s.ExpectedItems {
			if s.Observed[key] != count {
				return Decision{}, fmt.Errorf("%s scan changed group membership", s.Phase)
			}
		}
	}
	if s.Phase == Lock || s.Phase == Cleanup && s.winnersObserved != len(s.Winners) {
		return Decision{}, fmt.Errorf("winner lock was not confirmed in phase %s", s.Phase)
	}
	if s.legacy != nil {
		s.legacy.awaitingEnd = true
		return Decision{Intent: "recheck_filter", Reason: "grid_complete"}, nil
	}
	return s.finishPhase()
}

// The inventory order remains unchanged. After a mark the grid may reorder,
// so cleanup protects a number of locked copies per level tuple, not positions.
func (s *State) selectWinners() {
	for _, item := range s.Items {
		s.ExpectedItems[item.fingerprint()]++
		if item.Resolved != nil {
			s.Winners = append(s.Winners, item)
		}
	}
	if len(s.Winners) == 0 {
		return
	}
	sort.Slice(s.Winners, func(i, j int) bool { return better(s.Winners[i], s.Winners[j]) })
	s.Winners = s.Winners[:min(s.KeepCount, len(s.Winners))]
	s.Winner = s.Winners[0]
	s.keepByLevel = make(map[[3]int]int)
	for _, item := range s.Winners {
		s.keepByLevel[item.Resolved.Levels]++
		if !s.singlePage && (item.Cell.Mark != "lock" || s.legacy != nil) {
			s.toLock = append(s.toLock, item)
		}
	}
	if s.singlePage {
		s.planRevisits()
	}
}

func (s *State) finishPhase() (Decision, error) {
	switch s.Phase {
	case Inventory:
		s.selectWinners()
		if len(s.Winners) == 0 {
			s.finishGroup()
			return Decision{Intent: NextCombination, Reason: "no_eligible_items"}, nil
		}
		if len(s.toLock) == 0 {
			// All required locks were verified during inventory.
			s.Phase = Cleanup
			if !s.needsCleanup() {
				s.finishGroup()
				return Decision{Intent: NextCombination, Reason: "marks_verified"}, nil
			}
			return s.nextMark("winner_already_locked"), nil
		}
		s.Phase = Lock
		return s.nextMark("winner_selected"), nil
	case Cleanup:
		if s.legacy == nil && s.needsCleanup() {
			return Decision{}, fmt.Errorf("unconfirmed changes remain in the current group")
		}
		s.finishGroup()
		return Decision{Intent: NextCombination, Reason: "cleanup_verified"}, nil
	default:
		return Decision{}, fmt.Errorf("cannot finish reserve phase %s", s.Phase)
	}
}

// needsCleanup counts identical copies by their current, confirmed mark.
// All selected copies must be locked before this phase starts.
func (s *State) needsCleanup() bool {
	for k, n := range s.ExpectedItems {
		if k.Equipped || k.Quality != "flawless_gold" {
			continue
		}
		if k.Mark == "lock" {
			n -= s.keepByLevel[k.Levels]
		}
		if n > 0 && (k.Mark == "lock" || s.needsDiscard(k)) {
			return true
		}
	}
	return false
}

func (s *State) finishGroup() {
	s.GroupComplete = true
	s.Started = false
	s.revisits = nil
	s.Pending, s.Current, s.Expected = nil, nil, ""
	if s.legacy != nil {
		s.legacy.awaitingEnd = false
	}
}

// Invalidate coordinates after a mark. If we scrolled, use the scrollbar
// to return to the top without changing tabs or opening the filter.
func (s *State) rescan(reason string) Decision {
	swipes := s.swipes
	s.resetScan()
	intent := StartScan
	if swipes > 0 {
		if s.legacy != nil {
			s.legacy.needsFilter = true
			intent = "restart"
		} else {
			s.returning, s.backBudget = true, swipes
			intent = ReturnTop
		}
	}
	return Decision{Intent: intent, Reason: reason}
}

func (s *State) resetScan() {
	s.Epoch++
	s.singlePage, s.upgraded, s.revisits = false, 0, nil
	s.remainingEligible = -1
	s.Observed, s.Seen = make(map[fingerprint]int), make(map[Position]bool)
	s.Pending, s.Current, s.Expected = nil, nil, ""
	s.Started, s.ReachedEnd, s.winnersObserved = false, false, 0
	s.Cumulative, s.Columns, s.swipes = 0, 0, 0
	s.returning, s.backBudget = false, 0
	s.FilterConfirmed = [3]bool{}
	if s.legacy != nil {
		s.legacy.awaitingEnd = false
	}
}

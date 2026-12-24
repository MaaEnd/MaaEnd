// Package reserve evaluates ordered observations of essence groups for both
// live operation and offline replay. It never reads a screen or issues a click.
package reserve

import "fmt"

// RuleVersion changes when recorded decisions or required observations change.
const RuleVersion = "7"

// Event kinds identify observations in the order they arrive.
const (
	NextGroup       = "next_group"
	FilterConfirmed = "filter_confirmed"
	Count           = "count"
	BeginScan       = "begin_scan"
	GridObserved    = "grid_observed"
	DetailObserved  = "detail_observed"
	MarkConfirmed   = "mark_confirmed"
	ScanEnd         = "scan_end"
	BelowTop        = "below_top"
)

// Event carries only external input. Slot is one-based. A zero Total means
// an empty filter result for Count, never the bag capacity.
type Event struct {
	Kind         string `json:"kind"`
	Slot         int    `json:"slot,omitempty"`
	Total        int    `json:"total,omitempty"`
	Grid         *Grid  `json:"grid,omitempty"`
	Item         *Item  `json:"item,omitempty"`
	DetailMark   string `json:"detail_mark,omitempty"`
	AtTop        bool   `json:"at_top,omitempty"`
	Confirmation string `json:"confirmation,omitempty"`
}

// Grid is one scanner observation. Pointers distinguish missing data from
// valid zero coordinates, an unequipped item or a count of zero.
type Grid struct {
	Success          bool   `json:"success"`
	SelectedRow      *int   `json:"selected_row"`
	SelectedCol      *int   `json:"selected_col"`
	SelectedQuality  string `json:"selected_quality"`
	SelectedThumb    string `json:"selected_thumb_state"`
	SelectedEquipped *bool  `json:"selected_equipped"`
	// RemainingEligible counts confirmed unequipped gold cells queued after
	// this one on the current page. Older recordings have no such evidence.
	RemainingEligible *int `json:"remaining_eligible,omitempty"`
	ReachedEnd        bool `json:"reached_end"`
	CumulativeGrid    *int `json:"cumulative_grid"`
	Columns           int  `json:"cols"`
	ScanEpoch         *int `json:"scan_epoch"`
}

// Item is the canonical detail, with each level paired with its skill ID.
type Item struct {
	SkillIDs [3]int `json:"skill_ids"`
	Levels   [3]int `json:"levels"`
}

// Decision intents describe one next step. The caller maps these to UI operations.
const (
	Continue             = "continue"
	PrepareGroup         = "prepare_group"
	Finish               = "finish"
	NextEmptyCombination = "next_empty_combination"
	CloseEmptyFilter     = "close_empty_filter"
	StartScan            = "start_scan"
	Advance              = "advance"
	OpenDetail           = "open_detail"
	Swipe                = "swipe"
	StageEnd             = "stage_end"
	ClearDiscard         = "clear_discard"
	EnsureLocked         = "ensure_locked"
	EnsureUnlocked       = "ensure_unlocked"
	EnsureDiscarded      = "ensure_discarded"
	ReturnTop            = "return_top"
	SwipeBack            = "swipe_back"
	NextCombination      = "next_combination"
)

// Decision records the intended step and its reason. Thumb is the expected
// thumbnail after a detail confirmation, before the next scan.
type Decision struct {
	Intent  string    `json:"intent"`
	Reason  string    `json:"reason"`
	Thumb   string    `json:"thumb,omitempty"`
	Revisit *Position `json:"revisit,omitempty"`
}

// Apply consumes one observation and returns the next intent. An error means
// the caller must stop, without applying an operation for this event.
func (s *State) Apply(event Event) (Decision, error) {
	if s.legacy != nil {
		if d, err, handled := s.legacy.apply(s, event); handled {
			return d, err
		}
	}
	switch event.Kind {
	case NextGroup:
		return s.nextGroup()
	case FilterConfirmed:
		if event.Slot < 1 || event.Slot > 3 || s.Combination < 0 || s.Complete || s.GroupComplete || s.Started || s.Total >= 0 {
			return Decision{}, fmt.Errorf("unexpected filter confirmation for slot %d", event.Slot)
		}
		s.FilterConfirmed[event.Slot-1] = true
		return Decision{Intent: Continue, Reason: "slot_confirmed"}, nil
	case Count:
		return s.checkCount(event.Total)
	case BeginScan:
		return s.beginScan(event.AtTop)
	case BelowTop:
		if !s.returning || s.backBudget <= 0 || s.Started || s.GroupComplete {
			return Decision{}, fmt.Errorf("inventory did not return to the top of the filtered list")
		}
		s.backBudget--
		return Decision{Intent: SwipeBack, Reason: "filtered_list_below_top"}, nil
	case GridObserved:
		return s.observeGrid(event.Grid)
	case DetailObserved:
		if s.Pending == nil || event.Item == nil {
			return Decision{}, fmt.Errorf("missing pending cell or canonical detail")
		}
		// A selected border may change the thumbnail crop. Only the detail
		// buttons on the freshly opened item establish its actual mark.
		if s.legacy == nil {
			switch event.DetailMark {
			case "none", "lock", "discard":
				s.Pending.Mark = event.DetailMark
			default:
				return Decision{}, fmt.Errorf("missing or invalid detail mark %q", event.DetailMark)
			}
		}
		// Keep the observation independent of any reused decoder buffers.
		item := *event.Item
		return s.visit(&item)
	case MarkConfirmed:
		return s.confirm(event.Confirmation)
	case ScanEnd:
		return s.scanEnd()
	default:
		return Decision{}, fmt.Errorf("unknown reserve event %q", event.Kind)
	}
}

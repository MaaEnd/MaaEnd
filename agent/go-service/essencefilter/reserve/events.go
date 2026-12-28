// Package reserve 按顺序处理各组基质的观测事件，供实际任务和离线回放共用。
// 本包只做决策，不读取画面或执行点击。
package reserve

import "fmt"

// RuleVersion 标识决策规则版本。记录的决策或所需的观测数据发生变化时应更新版本。
const RuleVersion = "8"

// 事件类型用于区分按到达顺序处理的各类观测。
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

// Event 只携带外部输入。Slot 从 1 开始计数。
// Count 事件的 Total 为 0 表示筛选结果为空，与背包容量无关。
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

// Grid 保存扫描器的一次观测结果。指针用于区分字段缺失和零坐标、未装备、数量为零等有效值。
type Grid struct {
	Success          bool   `json:"success"`
	SelectedRow      *int   `json:"selected_row"`
	SelectedCol      *int   `json:"selected_col"`
	SelectedQuality  string `json:"selected_quality"`
	SelectedThumb    string `json:"selected_thumb_state"`
	SelectedEquipped *bool  `json:"selected_equipped"`
	// RemainingEligible 只统计当前页队列中排在本格之后、已确认未装备的金色基质。
	// 旧日志可能缺少该字段，不能按零处理。
	RemainingEligible *int `json:"remaining_eligible,omitempty"`
	ReachedEnd        bool `json:"reached_end"`
	CumulativeGrid    *int `json:"cumulative_grid"`
	Columns           int  `json:"cols"`
	ScanEpoch         *int `json:"scan_epoch"`
}

// 每次决策只给出下一步意图，由调用方映射到具体的界面操作。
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
	EnsureLocked         = "ensure_locked"
	EnsureDiscarded      = "ensure_discarded"
	ReturnTop            = "return_top"
	SwipeBack            = "swipe_back"
	NextCombination      = "next_combination"
)

// MarkBasis 保存标记依据，便于直接从日志排查。
// 盘点时的提前操作依据剩余队列，计划内的操作依据最后一颗入选基质的分数。
type MarkBasis struct {
	Score     int  `json:"score"`
	KeepCount int  `json:"keep_count"`
	Remaining *int `json:"remaining_eligible,omitempty"`
	Upgraded  int  `json:"upgraded,omitempty"`
	Cutoff    *int `json:"cutoff,omitempty"`
}

// Decision 记录下一步操作及其原因。Thumb 表示详情确认后、下次扫描前应看到的缩略图标记。
type Decision struct {
	Basis   *MarkBasis `json:"basis,omitempty"`
	Intent  string     `json:"intent"`
	Reason  string     `json:"reason"`
	Thumb   string     `json:"thumb,omitempty"`
	Revisit *Position  `json:"revisit,omitempty"`
}

// Apply 处理一个观测事件并返回下一步决策。若返回错误，调用方必须停止，不得执行本次操作。
func (s *State) Apply(event Event) (Decision, error) {
	switch event.Kind {
	case NextGroup:
		return s.nextGroup()
	case FilterConfirmed:
		if !s.filtering() || event.Slot < 1 || event.Slot > 3 {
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
		// 选中框可能改变缩略图的裁剪范围，实际标记以刚打开的详情页按钮为准。
		switch event.DetailMark {
		case "none", "lock", "discard":
			s.Pending.Mark = event.DetailMark
		default:
			return Decision{}, fmt.Errorf("missing or invalid detail mark %q", event.DetailMark)
		}
		// 复制观测数据，避免解码器复用缓冲区时改写已有记录。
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

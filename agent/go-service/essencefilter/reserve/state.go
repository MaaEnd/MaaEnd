package reserve

import "fmt"

// Inventory 阶段可原地弃置确定多余的 1/1/1，或提前锁定确定入选的基质。
// Lock 和 Cleanup 阶段在盘点完成后执行剩余的锁定和弃置操作。
const (
	Inventory = "inventory"
	Lock      = "lock"
	Cleanup   = "cleanup"
)

// Stats 只统计已确认的变更，不计入原本就符合目标标记的基质。
type Stats struct {
	AddedLocks      int `json:"added_locks"`
	RemovedLocks    int `json:"removed_locks"`
	ClearedDiscards int `json:"cleared_discards"`
	AddedDiscards   int `json:"added_discards"`
}

// State 保存当前组的观测记录和整次运行的计数。
// 调用方应将字段视为只读，统一通过 Apply 推进状态。
type State struct {
	Combinations    [][3]int
	StartGroup      int // 全局组合编号从 1 开始，包含起始组。
	KeepCount       int // 每组最多保留的未装备金色基质数量。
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
	Winners         []*Observation // 按强化消耗、锁定状态及位置规则排名。
	ExpectedItems   map[fingerprint]int
	changes         []change // 待确认的操作队列，先锁定再弃置。
	Epoch           int
	scan
}

// 布局变化时只重置扫描状态，保留当前组合、盘点记录及计划中尚未确认的操作。
type scan struct {
	Observed          map[fingerprint]int
	Seen              map[Position]bool
	Pending           *Cell  // 等待读取详情的格子。
	confirming        change // 等待确认标记的操作。
	Cumulative        int
	Columns           int
	swipes            int
	returning         bool
	backBudget        int
	Started           bool
	ReachedEnd        bool
	singlePage        bool
	upgraded          int // 此前已盘点且符合条件的强化基质数量。
	remainingEligible int // 扫描器未提供剩余候选数量时为 -1。
}

// NewWithCount 从第 start 组开始，每组最多保留 keepCount 颗。
// 组合编号从 1 开始，最上方的筛选项优先变化。
func NewWithCount(pools [3][]int, start, keepCount int) (*State, error) {
	if keepCount < 1 {
		return nil, fmt.Errorf("invalid reserve keep count %d", keepCount)
	}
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
	s := &State{StartGroup: start, KeepCount: keepCount, Combination: -1, Total: -1}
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
	return s, nil
}

// TotalGroups 返回本次要处理的组合总数，不计入起始组之前跳过的组合。
func (s *State) TotalGroups() int {
	return len(s.Combinations) - s.StartGroup + 1
}

// CurrentCell 返回等待读取详情或确认标记的格子快照。
func (s *State) CurrentCell() (Cell, bool) {
	if s.confirming.item != nil {
		return s.confirming.item.Cell, true
	}
	if s.Pending != nil {
		return *s.Pending, true
	}
	return Cell{}, false
}

// CombinationIDs 返回当前组合的词条 ID，没有活动组合时各项均为零。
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
	// 空组在核对数量时结束，非空组要等最后一个标记确认、操作队列清空后才能结算。
	// 两条路径都在这里计数，避免连续空组被漏计或重复计入。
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
	s.Items, s.Winners, s.changes, s.ExpectedItems = nil, nil, nil, nil
	s.resetScan()
	// 指定起始组只改变组合编号，不能据此假设弹窗已选中上一组。
	// 只有本次运行实际完成过一组，才可沿用未变化槽位的确认结果。
	if s.CompletedGroups > 0 {
		previous := s.Combinations[s.Combination-1]
		for slot, id := range s.CombinationIDs() {
			s.FilterConfirmed[slot] = id == previous[slot]
		}
	}
	return Decision{Intent: PrepareGroup, Reason: "new_combination"}, nil
}

func (s *State) filtering() bool {
	return s.Combination >= 0 && !s.Complete && !s.GroupComplete && !s.Started && s.Total < 0
}

func (s *State) checkCount(total int) (Decision, error) {
	if !s.filtering() || total < 0 || s.FilterConfirmed != [3]bool{true, true, true} {
		return Decision{}, fmt.Errorf("unexpected or unconfirmed filter count %d in phase %s", total, s.Phase)
	}
	s.Total = total
	if total == 0 {
		s.finishGroup()
		if s.Combination+1 < len(s.Combinations) {
			return Decision{Intent: NextEmptyCombination, Reason: "empty_combination"}, nil
		}
		return Decision{Intent: CloseEmptyFilter, Reason: "empty_combination"}, nil
	}
	return Decision{Intent: StartScan, Reason: "filter_count_confirmed"}, nil
}

func (s *State) beginScan(atTop bool) (Decision, error) {
	if s.Total <= 0 || s.Started || s.Complete || s.GroupComplete || s.returning != atTop {
		return Decision{}, fmt.Errorf("cannot start %s scan with count %d", s.Phase, s.Total)
	}
	// 当前组处理完毕前，沿用已核对的数量和筛选组合。
	s.returning, s.backBudget = false, 0
	s.Started, s.FilterConfirmed = true, [3]bool{}
	return Decision{Intent: Advance, Reason: "scan_started"}, nil
}

// scanEnd 确定本组的盘点结果。后续扫描只用于定位待操作的基质。
func (s *State) scanEnd() (Decision, error) {
	// Cumulative 是扫描器累计发现的格子数，Seen 只记录 Go 已处理的独立位置。
	// 两者都要与筛选数量一致，避免队列中还有未处理的格子就开始排名。
	if _, busy := s.CurrentCell(); !s.Started || !s.ReachedEnd || busy ||
		s.Cumulative != s.Total || len(s.Seen) != s.Total {
		return Decision{}, fmt.Errorf("incomplete %s scan: inventoried %d, tracked %d, expected %d", s.Phase, len(s.Seen), s.Cumulative, s.Total)
	}
	if s.Phase != Inventory {
		return Decision{}, fmt.Errorf("pending %s target not found in complete scan", s.Phase)
	}
	plan, err := Select(s.Items, s.KeepCount, s.singlePage)
	if err != nil {
		return Decision{}, err
	}
	// 盘点结束后，这份计数成为后续重扫的核对基准。resetScan 为新一轮分配独立的 Observed，
	// 只有确认标记变化后，才允许在 ExpectedItems 中更新对应副本的标记。
	s.ExpectedItems = s.Observed
	s.Winners = plan.Keep
	s.changes = plan.changes(s.Items)
	return s.nextMark(), nil
}

func (s *State) finishGroup() {
	s.GroupComplete = true
	s.Started = false
	s.changes = nil
}

// 标记变化后原坐标失效。若此前滑动过列表，沿滚动条回到顶部，不切换页签或重开筛选弹窗。
func (s *State) rescan(reason string) Decision {
	swipes := s.swipes
	s.resetScan()
	intent := StartScan
	if swipes > 0 {
		// 回滑次数以上一轮实际翻页次数为限。用尽次数仍未确认到顶时，BelowTop 会中止任务。
		s.returning, s.backBudget = true, swipes
		intent = ReturnTop
	}
	return Decision{Intent: intent, Reason: reason}
}

func (s *State) resetScan() {
	s.Epoch++
	s.scan = scan{Observed: make(map[fingerprint]int), Seen: make(map[Position]bool), remainingEligible: -1}
}

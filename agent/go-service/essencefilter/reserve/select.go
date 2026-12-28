package reserve

import (
	"fmt"
	"slices"
	"sort"
)

// Position 表示格子在本次盘点中的行列顺序。重扫后同一颗基质的位置可能改变。
type Position struct {
	Row int `json:"row"`
	Col int `json:"col"`
}

// Cell 保存打开详情前从格子上可见的属性。
type Cell struct {
	Position Position
	Mark     string
	Quality  string
	Equipped bool
}

func (c Cell) eligible() bool { return c.Quality == "flawless_gold" && !c.Equipped }

// Item 按界面显示顺序保存词条 ID 和对应等级。
type Item struct {
	SkillIDs [3]int `json:"skill_ids"`
	Levels   [3]int `json:"levels"`
}

// Observation 表示一条盘点记录。已排除的格子无需读取详情。
type Observation struct {
	Cell     Cell
	Resolved *Item
}

// Plan 将同组候选分为按排名排列的保留项和按盘点顺序排列的弃置项。
// 两个切片都引用原始记录，包含标记已符合预期的基质。
type Plan struct {
	Keep    []*Observation
	Discard []*Observation
}

// score 按各词条强化至当前等级累计消耗的材料计算总分。
func score(levels [3]int) (int, error) {
	attribute := [...]int{0, 30, 90, 210, 460, 910}
	series := [...]int{0, 120, 420}
	a, b, c := levels[0]-1, levels[1]-1, levels[2]-1
	if a < 0 || a >= len(attribute) || b < 0 || b >= len(attribute) || c < 0 || c >= len(series) {
		return 0, fmt.Errorf("invalid reserve levels %v", levels)
	}
	return attribute[a] + attribute[b] + series[c], nil
}

// Score 返回已校验的基质详情对应的强化总分。
func (o *Observation) Score() int {
	value, _ := score(o.Resolved.Levels)
	return value
}

// 最终排名和提前锁定共用同一套比较规则。
// 单屏下若仍有空余名额，从末尾的 1/1/1 开始补足。
func outranks(a, b *Observation, singlePage bool) bool {
	left, right := a.Score(), b.Score()
	if left != right {
		return left > right
	}
	p, q := a.Cell.Position, b.Cell.Position
	if singlePage && left == 0 {
		// 单屏的 1/1/1 只比较位置，已有锁定标记也不例外。多屏同分时仍优先保留已锁定项。
		p, q = q, p
	} else if (a.Cell.Mark == "lock") != (b.Cell.Mark == "lock") {
		return a.Cell.Mark == "lock"
	}
	return p.Row < q.Row || p.Row == q.Row && p.Col < q.Col
}

// Select 为同组候选生成最多保留 keepCount 颗的计划，保持输入内容和顺序不变。
func Select(items []*Observation, keepCount int, singlePage bool) (Plan, error) {
	if keepCount < 1 {
		return Plan{}, fmt.Errorf("invalid reserve keep count %d", keepCount)
	}
	var ranked []*Observation
	for _, item := range items {
		if item == nil {
			return Plan{}, fmt.Errorf("missing inventory entry")
		}
		if !item.Cell.eligible() {
			continue
		}
		if item.Resolved == nil {
			return Plan{}, fmt.Errorf("missing detail at %+v", item.Cell.Position)
		}
		if _, err := score(item.Resolved.Levels); err != nil {
			return Plan{}, err
		}
		ranked = append(ranked, item)
	}
	sort.Slice(ranked, func(i, j int) bool { return outranks(ranked[i], ranked[j], singlePage) })
	plan := Plan{Keep: ranked[:min(keepCount, len(ranked))]}
	// 单屏从末尾选取未强化副本，返回时再恢复它们在盘点中的先后顺序。
	if singlePage {
		first := sort.Search(len(plan.Keep), func(i int) bool { return plan.Keep[i].Score() == 0 })
		slices.Reverse(plan.Keep[first:])
	}
	kept := make(map[*Observation]bool, len(plan.Keep))
	for _, item := range plan.Keep {
		kept[item] = true
	}
	for _, item := range items {
		if item.Cell.eligible() && !kept[item] {
			plan.Discard = append(plan.Discard, item)
		}
	}
	return plan, nil
}

// remaining 为负表示缺少候选计数，不能提前弃置。多屏只用本页剩余候选判断名额是否充足。
// 单屏还可计入此前的强化项，后续即使全是 1/1/1，也会按位置排在当前项之前。
// 例如保留两颗时，已见一颗强化项且还剩一颗候选，单屏即可弃置当前的 1/1/1。
func canDiscardEarly(levels [3]int, remaining, upgraded, keepCount int, singlePage bool) bool {
	return levels == [3]int{1, 1, 1} && remaining >= 0 &&
		(remaining >= keepCount || singlePage && upgraded+remaining >= keepCount)
}

// 假设所有未查看的候选都优于当前项。扣除它们和已查看的更优项后，
// 仍有保留名额才能提前锁定当前项。
func canLockEarly(previous []*Observation, item *Observation, remaining, keepCount int, singlePage bool) bool {
	if remaining < 0 || remaining >= keepCount || !item.Cell.eligible() || item.Cell.Mark == "lock" {
		return false
	}
	slots := keepCount - remaining
	for _, other := range previous {
		// 此前已弃置的 1/1/1 无法挤掉新锁定的副本。
		if !other.Cell.eligible() || other.Cell.Mark == "discard" && other.Score() == 0 {
			continue
		}
		if outranks(other, item, singlePage) {
			slots--
			if slots == 0 {
				return false
			}
		}
	}
	return true
}

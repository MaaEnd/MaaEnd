package reserve

// change 指向盘点记录，执行前仍需核实点击目标。
type change struct {
	item *Observation
	mark string
}

// 先锁定所有保留项，再弃置多余副本。两类操作各自按盘点顺序执行，避免按分数来回跳转。
func (p Plan) changes(items []*Observation) []change {
	locks := make(map[*Observation]bool)
	for _, item := range p.Keep {
		locks[item] = item.Cell.Mark != "lock"
	}
	var out []change
	for _, item := range items {
		if locks[item] {
			out = append(out, change{item, "lock"})
		}
	}
	for _, item := range p.Discard {
		if item.Cell.Mark != "discard" {
			out = append(out, change{item, "discard"})
		}
	}
	return out
}

// nextMark 在生成计划和每次确认操作后统一分发下一步。重扫只重新定位，不重新排名。
func (s *State) nextMark() Decision {
	if len(s.changes) == 0 {
		s.finishGroup()
		return Decision{Intent: NextCombination, Reason: "marks_verified"}
	}
	next := s.changes[0]
	s.Phase = Cleanup
	if next.mark == "lock" {
		s.Phase = Lock
	}
	if !s.singlePage {
		return s.rescan("locate_planned_item")
	}
	pos := next.item.Cell.Position
	return Decision{Intent: Advance, Reason: "verify_planned_item", Revisit: &pos}
}

func (s *State) revisiting() bool { return s.singlePage && len(s.changes) > 0 }

// ReusesPage 判断下一步操作是否仍依赖当前页面布局。
func (s *State) ReusesPage() bool {
	return !s.GroupComplete && (s.Phase == Inventory || s.revisiting())
}

// 上一次标记可能让列表重排，旧坐标只能用于尝试定位。即使格子属性全部吻合，
// 也只能打开详情，仍需由 visit 核对词条、等级和实际标记后才能操作。
func (s *State) observeRevisit(g *Grid) Decision {
	cell := s.changes[0].item.Cell
	if g.ReachedEnd || *g.CumulativeGrid != s.Total || g.Columns != s.Columns ||
		*g.SelectedRow != cell.Position.Row || *g.SelectedCol != cell.Position.Col ||
		g.SelectedEquipped == nil || *g.SelectedEquipped || g.SelectedQuality != "flawless_gold" ||
		g.SelectedThumb != cell.Mark {
		// 已确认的操作可能改变同分项的锁定优先级。重扫只定位原计划的队首，避免重新排名改变保留名单。
		return s.rescan("revisit_grid_changed")
	}
	s.Pending = &cell
	return Decision{Intent: OpenDetail, Reason: "revisit_candidate"}
}

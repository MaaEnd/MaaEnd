package matchapi

func (e *Engine) poolBySlot(slot int) []SkillPool {
	return poolBySlot(e.data.SkillPools, slot)
}

func (e *Engine) skillNameByID(id int, pool []SkillPool) string {
	for _, s := range pool {
		if s.ID == id {
			return s.Chinese
		}
	}
	return ""
}

func matchSkillIDs(ocrIDs [3]int, targets []SkillCombination) (*SkillCombinationMatch, bool) {
	var matchedWeapons []WeaponData
	var skillIDs []int
	var skillsChinese []string

	for _, combination := range targets {
		if len(combination.SkillIDs) == 3 &&
			ocrIDs[0] == combination.SkillIDs[0] &&
			ocrIDs[1] == combination.SkillIDs[1] &&
			ocrIDs[2] == combination.SkillIDs[2] {
			if len(matchedWeapons) == 0 {
				skillIDs = append([]int(nil), combination.SkillIDs...)
				skillsChinese = append([]string(nil), combination.SkillsChinese...)
			}
			matchedWeapons = append(matchedWeapons, combination.Weapon)
		}
	}

	if len(matchedWeapons) == 0 {
		return nil, false
	}

	return &SkillCombinationMatch{
		SkillIDs:      skillIDs,
		SkillsChinese: skillsChinese,
		Weapons:       matchedWeapons,
	}, true
}

// etchCost is the Coolant Gel (冷却脂) that guarantees each etch step, from the game's
// GemEnhanceTable: pools 1 and 2 from 1→2 to 5→6, pool 3 from 1→2 to 2→3.
var etchCost = [3][]int{
	{30, 60, 120, 250, 450},
	{30, 60, 120, 250, 450},
	{120, 300},
}

// cheapestByTotal[t] is the Coolant Gel of the cheapest level pattern whose levels add
// up to t; totals that no pattern reaches stay -1.
var cheapestByTotal = cheapestPatternCosts()

// coolantValue returns the Coolant Gel needed to raise the three pools from level 1 to
// levels (pool order), or false when a level is outside its pool's range.
func coolantValue(levels [3]int) (int, bool) {
	sum := 0
	for pool, lv := range levels {
		steps := etchCost[pool]
		if lv < 1 || lv > len(steps)+1 {
			return 0, false
		}
		for _, cost := range steps[:lv-1] {
			sum += cost
		}
	}
	return sum, true
}

func cheapestPatternCosts() []int {
	maxLv := [3]int{len(etchCost[0]) + 1, len(etchCost[1]) + 1, len(etchCost[2]) + 1}
	costs := make([]int, maxLv[0]+maxLv[1]+maxLv[2]+1)
	for t := range costs {
		costs[t] = -1
	}
	for a := 1; a <= maxLv[0]; a++ {
		for b := 1; b <= maxLv[1]; b++ {
			for c := 1; c <= maxLv[2]; c++ {
				value, _ := coolantValue([3]int{a, b, c})
				if t := a + b + c; costs[t] < 0 || value < costs[t] {
					costs[t] = value
				}
			}
		}
	}
	return costs
}

// equivalentTotal converts levels (pool order) into the highest total level whose
// cheapest pattern needs no more Coolant Gel than they do: 1-1-2 costs the same as
// 3-2-1 and counts as 6. It is never below the plain sum, so a threshold on it keeps
// every essence that the same threshold on the plain sum keeps.
func equivalentTotal(levels [3]int) (int, bool) {
	value, ok := coolantValue(levels)
	if !ok {
		return 0, false
	}
	for t := len(cheapestByTotal) - 1; t >= 0; t-- {
		if cost := cheapestByTotal[t]; cost >= 0 && cost <= value {
			return t, true
		}
	}
	return 0, false
}

// matchFuturePromising returns the equivalent total level of an essence whose three
// affixes are all read, and whether it reaches minTotal. A level beyond its pool's
// maximum can only be a misread; such an essence keeps the plain sum, as before.
func (e *Engine) matchFuturePromising(ocrSkills [3]string, levels [3]int, minTotal int) (int, bool) {
	if minTotal <= 0 {
		return 0, false
	}
	for i, s := range ocrSkills {
		if s == "" || levels[i] < 1 {
			return 0, false
		}
	}
	total := levels[0] + levels[1] + levels[2]
	if equiv, ok := equivalentTotal(levels); ok {
		total = equiv
	}
	return total, total >= minTotal
}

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

func (e *Engine) matchFuturePromising(ocrSkills [3]string, levels [3]int, minTotal int) bool {
	if minTotal <= 0 {
		return false
	}
	for i, s := range ocrSkills {
		if s == "" {
			return false
		}
		if levels[i] < 1 {
			return false
		}
	}
	sum := levels[0] + levels[1] + levels[2]
	return sum >= minTotal
}

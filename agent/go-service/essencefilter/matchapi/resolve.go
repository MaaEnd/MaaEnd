package matchapi

// ResolvedEssence contains one skill per pool, ordered by ability, attribute and series.
type ResolvedEssence struct {
	SkillIDs [3]int
	Levels   [3]int
}

// ResolveOCR uses the same affix names and level limits as inventory scans without
// applying any weapon targets. A repeated pool cannot form a filter combination.
func (e *Engine) ResolveOCR(ocr OCRInput) (*ResolvedEssence, error) {
	skills, err := e.InventorySkills(ocr)
	if err != nil {
		return nil, err
	}
	var result ResolvedEssence
	for _, skill := range skills {
		slot := skill.Pool - 1
		if slot < 0 || slot >= len(result.Levels) || result.Levels[slot] != 0 {
			return nil, nil
		}
		result.SkillIDs[slot] = skill.ID
		result.Levels[slot] = skill.Level
	}
	return &result, nil
}

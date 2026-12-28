package matchapi

// ResolvedEssence 按能力值、属性、系列技能的顺序保存每个词条池中的一个词条。
type ResolvedEssence struct {
	SkillIDs [3]int
	Levels   [3]int
}

// ResolveOCR 沿用盘点的词条名称和等级限制，不应用武器筛选条件。
// 同一词条池出现多次时无法组成有效的筛选组合。
func (e *Engine) ResolveOCR(ocr OCRInput) (*ResolvedEssence, error) {
	skills, err := e.InventorySkills(ocr)
	if err != nil {
		return nil, err
	}
	return orderByPool(skills), nil
}

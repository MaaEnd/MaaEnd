package matchapi

import "testing"

func resolveTestEngine() *Engine {
	return &Engine{
		locale: LocaleCN,
		essenceNames: essenceNames{
			"敏捷提升": {1, 4}, "力量提升": {1, 9},
			"攻击提升": {2, 8}, "生命提升": {2, 11},
			"强攻": {3, 2}, "粉碎": {3, 7},
		},
		targetsCache: make(map[string][]SkillCombination),
	}
}

func TestResolveOCRWithoutWeaponTargets(t *testing.T) {
	e := resolveTestEngine()
	ocr := OCRInput{Skills: [3]string{"强攻", "敏捷提升", "攻击提升"}, Levels: [3]int{3, 6, 2}}
	resolved, err := e.ResolveOCR(ocr)
	if err != nil {
		t.Fatal(err)
	}
	want := ResolvedEssence{SkillIDs: [3]int{4, 8, 2}, Levels: [3]int{6, 2, 3}}
	if resolved == nil || *resolved != want {
		t.Fatalf("ResolveOCR() = %+v, want %+v", resolved, want)
	}
	if len(e.targetsCache) != 0 {
		t.Fatal("ResolveOCR built weapon targets")
	}
	// 盘点接口解析词条后仍按原有规则筛选武器。
	skills, err := e.InventorySkills(ocr)
	if err != nil {
		t.Fatal(err)
	}
	if matched := e.InventoryMatch(skills); matched != nil {
		t.Fatalf("InventoryMatch() = %+v, want nil", matched)
	}
	e.data.Weapons = []WeaponData{{InternalID: "sample", Rarity: 4, SkillIDs: []int{4, 8, 2}}}
	e.targetsCache = make(map[string][]SkillCombination)
	matched := e.InventoryMatch(skills)
	if matched == nil || matched.SkillIDs != resolved.SkillIDs || matched.Levels != resolved.Levels ||
		len(matched.Weapons) != 1 || matched.Weapons[0].InternalID != "sample" {
		t.Fatalf("matched inventory changed: %+v", matched)
	}
}

func TestInventoryMatchRejectsInvalidPoolsBeforeWeaponLookup(t *testing.T) {
	e := resolveTestEngine()
	for _, pool := range []int{0, 1, 3, 4} {
		skills := [3]InventorySkill{{Pool: 1, ID: 4}, {Pool: pool, ID: 8, Level: 2}, {Pool: 3, ID: 2, Level: 3}}
		if e.InventoryMatch(skills) != nil || len(e.targetsCache) != 0 {
			t.Fatalf("invalid pool sequence reached weapon lookup: %v", skills)
		}
	}
}

func TestResolveOCRValidatesEverySkillAndLevel(t *testing.T) {
	for _, tt := range []struct {
		name    string
		ocr     OCRInput
		wantErr bool
		wantNil bool
	}{
		{"duplicate pool", OCRInput{[3]string{"敏捷提升", "力量提升", "强攻"}, [3]int{1, 6, 1}}, false, true},
		{"duplicate with invalid level", OCRInput{[3]string{"敏捷提升", "力量提升", "强攻"}, [3]int{1, 7, 1}}, true, true},
		{"unknown skill", OCRInput{[3]string{"不存在的词条", "攻击提升", "强攻"}, [3]int{1, 1, 1}}, true, true},
		{"series level four", OCRInput{[3]string{"强攻", "敏捷提升", "攻击提升"}, [3]int{4, 1, 1}}, true, true},
		{"zero level", OCRInput{[3]string{"敏捷提升", "攻击提升", "强攻"}, [3]int{0, 1, 1}}, true, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := resolveTestEngine().ResolveOCR(tt.ocr)
			if (err != nil) != tt.wantErr || (got == nil) != tt.wantNil {
				t.Fatalf("ResolveOCR() = %+v, %v", got, err)
			}
		})
	}
}

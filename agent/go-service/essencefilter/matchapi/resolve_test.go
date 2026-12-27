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
	// The inventory API still applies its existing weapon filter after resolution.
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
	if matched == nil || matched.Levels != want.Levels || len(matched.Weapons) != 1 {
		t.Fatalf("matched inventory changed: %+v", matched)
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

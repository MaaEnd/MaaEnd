package matchapi

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/resource"
)

const testDataDir = "../../../../assets/data/EssenceFilter"

func newTestEngine(t *testing.T, locale string) *Engine {
	t.Helper()
	e, err := NewEngineFromDirWithLocale(testDataDir, locale)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func readTestWeapons(raw *WeaponsOutputRaw) error {
	return resource.ReadJsonResource(filepath.Join(testDataDir, "weapons_output.json"), raw)
}

func sortedWeaponNames(weapons []WeaponData) []string {
	names := []string{}
	for _, w := range weapons {
		names = append(names, w.ChineseName)
	}
	slices.Sort(names)
	return names
}

// Every weapon's own skill names, in every input language, resolve to that weapon's skill IDs.
func TestWeaponSkillNamesResolveInEveryLocale(t *testing.T) {
	raw := WeaponsOutputRaw{}
	if err := readTestWeapons(&raw); err != nil {
		t.Fatal(err)
	}
	for _, locale := range []string{LocaleCN, LocaleTC, LocaleEN, LocaleJP, LocaleKR} {
		e := newTestEngine(t, locale)
		byID := map[string]WeaponData{}
		for _, w := range e.Weapons() {
			byID[w.InternalID] = w
		}
		reachable := map[essenceRef]bool{}
		for _, ref := range e.essenceNames {
			reachable[ref] = true
		}
		for pool := 1; pool <= 3; pool++ {
			for _, s := range poolBySlot(e.SkillPools(), pool) {
				if !reachable[essenceRef{pool: pool, id: s.ID}] {
					t.Errorf("%s: pool %d %s has no name", locale, pool, s.Chinese)
				}
			}
		}
		for _, entry := range raw {
			w, ok := byID[entry.InternalID]
			if !ok {
				continue
			}
			names := pickLocalizedSkillSlice(entry.Skills, locale)
			for i, name := range names {
				// Essences show only the part before the separator (力量提升·小 shows as 力量提升).
				if cut := strings.IndexAny(name, "·・:：["); cut >= 0 {
					name = name[:cut]
				}
				ref, ok := e.resolveEssenceName(name)
				if !ok || ref != (essenceRef{pool: i + 1, id: w.SkillIDs[i]}) {
					t.Errorf("%s: %s skill %q resolved to %v, %v; want pool %d id %d", locale, entry.InternalID, name, ref, ok, i+1, w.SkillIDs[i])
				}
			}
		}
	}
}

// A right-truncated Simplified Chinese name must not be mistaken for another affix.
func TestTruncatedNamesSimplifiedChinese(t *testing.T) {
	e := newTestEngine(t, LocaleCN)
	for name, ref := range e.essenceNames {
		runes := []rune(name)
		for n := minTruncatedRunes; n < len(runes); n++ {
			if got, ok := e.resolveEssenceName(string(runes[:n])); !ok || got != ref {
				t.Errorf("%q (cut from %q) resolved to %v, %v; want %v", string(runes[:n]), name, got, ok, ref)
			}
		}
	}
}

func TestMatchOCRSimplifiedChinese(t *testing.T) {
	e := newTestEngine(t, LocaleCN)
	opts := EssenceFilterOptions{
		Rarity6Weapon:            true,
		Rarity5Weapon:            true,
		Rarity4Weapon:            true,
		KeepFuturePromising:      true,
		FuturePromisingMinTotal:  6,
		LockFuturePromising:      true,
		KeepSlot3Level3Practical: true,
		Slot3MinLevel:            3,
		LockSlot3Practical:       true,
		DiscardUnmatched:         true,
	}
	cases := []struct {
		name           string
		skills         [3]string
		levels         [3]int
		wantKind       MatchKind
		wantWeapons    []string
		wantLock       bool
		wantDiscard    bool
		wantUnresolved []string
	}{
		{"weapon", [3]string{"智识提升", "治疗效率提升", "附术"}, [3]int{1, 1, 1}, MatchExact, []string{"沧溟星梦"}, true, false, nil},
		{"weapon out of pool order", [3]string{"附术", "治疗效率提升", "智识提升"}, [3]int{1, 1, 1}, MatchExact, []string{"沧溟星梦"}, true, false, nil},
		// As read in the warehouse: the OCR box cuts the long name, and 迸发 is always read as 进发.
		{"truncated name and misread alias", [3]string{"力量提升", "终结技充能效率", "进发"}, [3]int{1, 1, 1}, MatchExact, []string{"探骊", "突击流星"}, true, false, nil},
		// Essences show 法术伤害提升 / 源石技艺提升 where weapons show 法术提升 / 源石技艺强度提升.
		{"essence name 法术伤害提升", [3]string{"智识提升", "法术伤害提升", "夜幕"}, [3]int{1, 1, 1}, MatchExact, []string{"遗忘"}, true, false, nil},
		{"essence name 源石技艺提升", [3]string{"力量提升", "源石技艺提升", "压制"}, [3]int{1, 1, 1}, MatchExact, []string{"幻想苦痛"}, true, false, nil},
		{"two pool-3 affixes match no weapon", [3]string{"智识提升", "医疗", "附术"}, [3]int{1, 1, 1}, MatchNone, []string{}, false, true, nil},
		{"two pool-3 affixes keep the practical rule", [3]string{"智识提升", "医疗", "附术"}, [3]int{1, 3, 1}, MatchSlot3Level3Practical, []string{}, true, false, nil},
		{"three pool-1 affixes", [3]string{"智识提升", "力量提升", "敏捷提升"}, [3]int{1, 1, 1}, MatchNone, []string{}, false, true, nil},
		{"future promising", [3]string{"力量提升", "攻击提升", "医疗"}, [3]int{2, 2, 2}, MatchFuturePromising, []string{}, true, false, nil},
		{"misread affix", [3]string{"智识提升", "区疗", "附术"}, [3]int{1, 1, 1}, MatchUnresolved, []string{}, false, false, []string{"区疗"}},
		{"misread affix next to a weapon combination", [3]string{"意志提升", "区疗", "追袭"}, [3]int{1, 1, 1}, MatchUnresolved, []string{}, false, false, []string{"区疗"}},
		{"misread inside a long name", [3]string{"智识提升", "区疗效率提升", "附术"}, [3]int{1, 1, 1}, MatchUnresolved, []string{}, false, false, []string{"区疗效率提升"}},
		{"no Chinese text", [3]string{"智识提升", "1111", "附术"}, [3]int{1, 1, 1}, MatchUnresolved, []string{}, false, false, []string{"1111"}},
		{"too short to be a cut name", [3]string{"智识提升", "治疗效", "附术"}, [3]int{1, 1, 1}, MatchUnresolved, []string{}, false, false, []string{"治疗效"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, err := e.MatchOCR(OCRInput{Skills: tc.skills, Levels: tc.levels}, opts)
			if err != nil {
				t.Fatal(err)
			}
			got := sortedWeaponNames(r.Weapons)
			if r.Kind != tc.wantKind || !slices.Equal(got, tc.wantWeapons) || r.ShouldLock != tc.wantLock ||
				r.ShouldDiscard != tc.wantDiscard || !slices.Equal(r.Unresolved, tc.wantUnresolved) {
				t.Fatalf("got kind=%d weapons=%v lock=%v discard=%v unresolved=%v; want kind=%d weapons=%v lock=%v discard=%v unresolved=%v",
					r.Kind, got, r.ShouldLock, r.ShouldDiscard, r.Unresolved,
					tc.wantKind, tc.wantWeapons, tc.wantLock, tc.wantDiscard, tc.wantUnresolved)
			}
		})
	}
}

func TestInventorySkillsSimplifiedChinese(t *testing.T) {
	e := newTestEngine(t, LocaleCN)
	id := func(pool int, name string) int {
		for _, s := range poolBySlot(e.SkillPools(), pool) {
			if s.Chinese == name {
				return s.ID
			}
		}
		t.Fatalf("pool %d has no %s", pool, name)
		return 0
	}

	skills, err := e.InventorySkills(OCRInput{Skills: [3]string{"力量提升", "终结技充能效率", "进发"}, Levels: [3]int{1, 2, 3}})
	if err != nil {
		t.Fatal(err)
	}
	want := [3]InventorySkill{{Pool: 1, ID: id(1, "力量"), Level: 1}, {Pool: 2, ID: id(2, "终结技充能"), Level: 2}, {Pool: 3, ID: id(3, "迸发"), Level: 3}}
	if skills != want {
		t.Fatalf("got %v, want %v", skills, want)
	}

	skills, err = e.InventorySkills(OCRInput{Skills: [3]string{"智识提升", "医疗", "附术"}, Levels: [3]int{1, 1, 1}})
	if err != nil {
		t.Fatal(err)
	}
	if skills[1].Pool != 3 || skills[2].Pool != 3 {
		t.Fatalf("repeated pool not kept: %v", skills)
	}

	var unresolved *UnresolvedError
	_, err = e.InventorySkills(OCRInput{Skills: [3]string{"智识提升", "区疗", "附术"}, Levels: [3]int{1, 1, 1}})
	if !errors.As(err, &unresolved) || !slices.Equal(unresolved.Texts, []string{"区疗"}) {
		t.Fatalf("misread affix: got %v, want UnresolvedError for 区疗", err)
	}
	// A misread level is not an unknown affix.
	_, err = e.InventorySkills(OCRInput{Skills: [3]string{"力量提升", "攻击提升", "压制"}, Levels: [3]int{1, 1, 4}})
	if err == nil || errors.As(err, &unresolved) {
		t.Fatalf("invalid level: got %v, want a level error", err)
	}
}

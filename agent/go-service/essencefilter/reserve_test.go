package essencefilter

import (
	"fmt"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/matchapi"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reserve"
)

func TestReserveFullCartesianProduct(t *testing.T) {
	_, filename, _, _ := runtime.Caller(0)
	dataDir := filepath.Join(filepath.Dir(filename), "..", "..", "..", "assets", "data", "EssenceFilter")
	engine, err := matchapi.NewEngineFromDirWithLocale(dataDir, "CN")
	if err != nil {
		t.Fatal(err)
	}
	pools := engine.SkillPools()
	ids, err := reservePoolIDs(pools)
	if err != nil {
		t.Fatal(err)
	}
	s, err := reserve.New(ids)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Combinations) != 840 {
		t.Fatalf("got %d groups, want 840", len(s.Combinations))
	}
	for i, want := range map[int][3]int{
		0: {4, 2, 6}, 1: {2, 2, 6}, 2: {3, 2, 6}, 3: {5, 2, 6}, 4: {1, 2, 6},
		5: {4, 9, 6}, 59: {1, 4, 6}, 60: {4, 2, 3}, 839: {1, 4, 7},
	} {
		if got := s.Combinations[i]; got != want {
			t.Errorf("group %d = %v, want %v", i+1, got, want)
		}
	}
	missing := pools
	missing.Slot2 = missing.Slot2[1:]
	if _, err := reservePoolIDs(missing); err == nil {
		t.Fatal("incomplete filter layout accepted")
	}
	duplicate := pools
	duplicate.Slot3 = append([]matchapi.SkillPool(nil), pools.Slot3...)
	duplicate.Slot3[1] = duplicate.Slot3[0]
	if _, err := reservePoolIDs(duplicate); err == nil {
		t.Fatal("repeated filter ID accepted")
	}
	groups := make(map[[3]int]bool)
	tr := reserveProgressTranslator(t)
	st := &RunState{MatchEngine: engine, CurrentSkillLevels: [3]int{2, 1, 3}}
	for _, group := range s.Combinations {
		if groups[group] {
			t.Fatalf("duplicate combination %v", group)
		}
		groups[group] = true
		// Resolve the displayed names in panel order, including combinations
		// with no compatible weapon, and keep levels paired with their skills.
		for i, pool := range [3]int{3, 1, 2} {
			st.CurrentSkills[i] = tr(fmt.Sprintf("option.AutoEssenceSkill.s%d_%d", pool, group[pool-1]))
		}
		item, err := st.reserveDetail()
		if err != nil || item.SkillIDs != group || item.Levels != [3]int{1, 3, 2} {
			t.Fatalf("group %v, names %v: resolved %+v, err %v", group, st.CurrentSkills, item, err)
		}
	}
	for _, weapon := range engine.Weapons() {
		delete(groups, [3]int{weapon.SkillIDs[0], weapon.SkillIDs[1], weapon.SkillIDs[2]})
	}
	if len(groups) == 0 {
		t.Fatal("reserve combinations were limited to current weapon targets")
	}
}

func TestParseReserveCountsUsesFilterResultScope(t *testing.T) {
	for _, tt := range []struct {
		text string
		want int
	}{{"0", 0}, {"1636", 1636}, {" 4 ", 4}} {
		got, err := parseReserveCount(tt.text)
		if err != nil || got != tt.want {
			t.Fatalf("parse %q = %d, %v", tt.text, got, err)
		}
	}
	for _, text := range []string{"1636/2000", "武器基质1636/2000", "-1", "no count"} {
		if _, err := parseReserveCount(text); err == nil {
			t.Fatalf("non-filter count %q was accepted", text)
		}
	}
}

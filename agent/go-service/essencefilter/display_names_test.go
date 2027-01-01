package essencefilter

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/matchapi"
)

func TestDisplayNamesPreserveMatchingData(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	dir := filepath.Join(filepath.Dir(file), "../../../assets/data/EssenceFilter")
	cn, err := matchapi.NewEngineFromDirWithLocale(dir, matchapi.LocaleCN)
	if err != nil {
		t.Fatal(err)
	}
	en := loadDisplayNames(dir, matchapi.LocaleEN)
	source := cn.Weapons()
	if len(source) == 0 {
		t.Fatal("no weapons loaded")
	}
	original := source[0].ChineseName
	translated := en.Weapons(source)
	han := func(r rune) bool { return unicode.Is(unicode.Han, r) }
	for i, w := range translated {
		if w.InternalID != source[i].InternalID || w.ChineseName == "" || strings.ContainsFunc(w.ChineseName, han) {
			t.Errorf("invalid display label for %s: %q", w.InternalID, w.ChineseName)
		}
	}
	restored := loadDisplayNames(dir, matchapi.LocaleCN).Weapons(translated)
	for i, w := range restored {
		if w.ChineseName != source[i].ChineseName || w.InternalID != source[i].InternalID {
			t.Errorf("failed to restore Chinese label for %s", w.InternalID)
		}
	}
	if source[0].ChineseName != original {
		t.Fatal("display changed matcher data")
	}
	if en.Skill(0, -1, "fallback") != "fallback" {
		t.Fatal("missing skill lost its label")
	}
	pools := cn.SkillPools()
	for i, pool := range [][]matchapi.SkillPool{pools.Slot1, pools.Slot2, pools.Slot3} {
		for _, s := range pool {
			if name := en.Skill(i+1, s.ID, ""); name == "" || strings.ContainsFunc(name, han) {
				t.Errorf("missing English label for slot %d skill %d", i+1, s.ID)
			}
		}
	}
}

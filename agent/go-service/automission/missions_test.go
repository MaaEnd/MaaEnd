package automission

import (
	"compress/gzip"
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"testing"
)

func loadTestMissions(t *testing.T) map[string]missionData {
	t.Helper()
	f, err := os.Open("../../../assets/" + missionsPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var missions map[string]missionData
	if err := json.NewDecoder(r).Decode(&missions); err != nil {
		t.Fatal(err)
	}
	return missions
}

// 中文能唯一匹配的任务标题，英文也要匹配到同一个任务。
func TestEnglishTitlesFindTheSameMission(t *testing.T) {
	missions := loadTestMissions(t)
	var titles []textEntry
	for id, m := range missions {
		titles = append(titles, textEntry{missionID: id, variants: variantsOf(m.MissionName)})
	}
	found := 0
	for _, m := range missions {
		want, ok := lookupByPrefix(m.MissionName.ZhCN, titles)
		if !ok {
			continue
		}
		if got, _ := lookupByPrefix(m.MissionName.EnUS, titles); got != want {
			t.Errorf("%q matched %q, want %q", m.MissionName.EnUS, got, want)
		}
		found++
	}
	if found == 0 {
		t.Fatal("no title matched")
	}
	t.Logf("%d titles", found)
}

// 每条步骤用自己的英文名称查找，候选里必须有它自己。
func TestEnglishObjectivesFindThemselves(t *testing.T) {
	total := 0
	for id, m := range loadTestMissions(t) {
		quests := indexQuests(m)
		for _, quest := range m.QuestDic {
			for _, objective := range quest.ObjectiveList {
				for _, entry := range objectiveEntries(quest.QuestID, objective) {
					english := objective.Description.EnUS
					if entry.DescIndex >= 0 {
						english = objective.MultipleDescription[entry.DescIndex].EnUS
					}
					got, _ := lookupObjective(english, quests)
					want := objectiveIDsOf([]objectiveEntry{entry})[0]
					if ids := objectiveIDsOf(got); !slices.Contains(ids, want) {
						t.Errorf("%s: %q found %v, want %s", id, english, ids, want)
					}
					total++
				}
			}
		}
	}
	t.Logf("%d objectives", total)
}

func TestInteractTextsAreValidPatterns(t *testing.T) {
	names := textVariants([]missionText{{ZhCN: "？？？", EnUS: "???"}, {EnUS: "Manage Depot"}})
	if want := []string{"？？？", `\?\?\?`, `Manage\s*Depot`}; !slices.Equal(names, want) {
		t.Errorf("got %q, want %q", names, want)
	}
	for _, text := range fallbackInteractTexts {
		if _, err := regexp.Compile(text); err != nil {
			t.Error(err)
		}
	}
}

package essencefilter

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/matchapi"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reserve"
)

func TestReserveFilterChangesOnlyRequiredSlots(t *testing.T) {
	root, err := filepath.Abs("../../../assets")
	if err != nil {
		t.Fatal(err)
	}
	engine, err := matchapi.NewEngineFromDir(filepath.Join(root, "data", "EssenceFilter"))
	if err != nil {
		t.Fatal(err)
	}
	pools, err := reservePoolIDs(engine.SkillPools())
	if err != nil {
		t.Fatal(err)
	}
	catalog := filepath.Join(root, "locales", "interface", "zh_cn.json")
	labels, err := loadReserveFilterLabels(catalog, pools)
	if err != nil {
		t.Fatal(err)
	}
	if labels[0][4] != "^敏捷提升$" || labels[1][6] != "^源石技艺提升$" || labels[2][12] != "^迸发$" {
		t.Fatalf("incomplete game labels: %v", labels)
	}
	if _, err := loadReserveFilterLabels(catalog, [3][]int{{999}}); err == nil {
		t.Fatal("accepted missing label")
	}
	if _, err := loadReserveFilterLabels(catalog, [3][]int{{4, 4}}); err == nil {
		t.Fatal("accepted ambiguous label")
	}

	// 连续空组在弹窗内处理。从第 60 组进入第 61 组时三个槽位都要变更，直接从第 61 组启动则先重置。
	for _, start := range []int{1, 61, 815} {
		s, err := reserve.NewWithCount(pools, start, 1)
		if err != nil {
			t.Fatal(err)
		}
		apply := func(event reserve.Event) {
			t.Helper()
			if _, err := s.Apply(event); err != nil {
				t.Fatal(err)
			}
		}
		var last [3]int
		for group := start; group <= len(s.Combinations); group++ {
			apply(reserve.Event{Kind: reserve.NextGroup})
			current := s.CombinationIDs()
			for i, id := range current {
				if id == last[i] {
					continue
				}
				nodes, err := reserveFilterOverride(s, labels)
				if err != nil {
					t.Fatal(err)
				}
				checkFilterSlot(t, nodes, group, i, group == start, labels[i][last[i]], labels[i][id])
				raw := []byte(fmt.Sprintf(`{"slot":%d,"selection":"target"}`, i+1))
				event, err := reserveFilterConfirmation(s, raw)
				if err != nil || event.Kind != reserve.FilterConfirmed || event.Slot != i+1 {
					t.Fatalf("group %d slot %d: %v, %v", group, i+1, event, err)
				}
				apply(event)
			}
			nodes, err := reserveFilterOverride(s, labels)
			if err != nil {
				t.Fatal(err)
			}
			checkFilterNext(t, nodes, "EssenceReserveFilterConfirm", "EssenceReserveCheckFilterCount")
			apply(reserve.Event{Kind: reserve.Count})
			last = current
		}
	}
}

func checkFilterSlot(t *testing.T, nodes map[string]any, group, i int, first bool, previous, target string) {
	t.Helper()
	check := func(action, selection, expected string) {
		t.Helper()
		node := nodes["EssenceReserveFilter"+action].(map[string]any)
		param := node["recognition"].(map[string]any)["param"].(map[string]any)
		args := param["custom_recognition_param"].(map[string]any)
		if node["enabled"] != (expected != "") || param["custom_recognition"] != "EssenceReserveFilterSelectionRecognition" ||
			args["slot"] != i+1 || args["selection"] != selection || args["expected"] != expected {
			t.Fatalf("group %d slot %d %s: got %v, want %q (%s)", group, i+1, action, node, expected, selection)
		}
	}
	check("Clear", "previous", previous)
	check("Select", "empty", target)
	check("Confirm", "target", target)
	wantAction := "EssenceReserveFilterClear"
	if first {
		wantAction = "EssenceReserveFilterSelect"
	}
	const scroll = "EssenceReserveFilterScroll"
	swipe := nodes[scroll].(map[string]any)["action"].(map[string]any)["param"].(map[string]any)
	if !slices.Equal(swipe["end"].([]int), []int{1097, []int{200, 338, 510}[i]}) {
		t.Fatalf("wrong swipe for slot %d: %v", i+1, swipe)
	}
	entry := []string{scroll}
	if i == 0 {
		entry = []string{wantAction, scroll}
	}
	checkFilterNext(t, nodes, scroll, wantAction)
	checkFilterNext(t, nodes, "EssenceReserveFilterConfirm", scroll)
	checkFilterNext(t, nodes, "EssenceReserveNextEmptyCombination", entry...)
	if first {
		entry = []string{"EssenceReserveResetFilter"}
	}
	checkFilterNext(t, nodes, "EssenceReserveOpenFilter", entry...)
}

func checkFilterNext(t *testing.T, nodes map[string]any, name string, want ...string) {
	t.Helper()
	got := nodes[name].(map[string]any)["next"].([]string)
	if !slices.Equal(got, want) {
		t.Fatalf("%s: got %v, want %v", name, got, want)
	}
}

func TestReserveFilterRejectsStaleResults(t *testing.T) {
	s := &reserve.State{FilterConfirmed: [3]bool{true, false, true}}
	for _, raw := range []string{"", "null", `{"slot":1,"selection":"target"}`, `{"slot":3,"selection":"target"}`,
		`{"slot":2,"selection":"previous"}`, `{"slot":2,"selection":"empty"}`, `{"slot":2}`, `{"selection":"target"}`} {
		if _, err := reserveFilterConfirmation(s, []byte(raw)); err == nil {
			t.Errorf("accepted invalid slot confirmation %q", raw)
		}
	}
	s.FilterConfirmed[1] = true
	if _, err := reserveFilterConfirmation(s, []byte(`{"slot":2,"selection":"target"}`)); err == nil {
		t.Fatal("accepted duplicate confirmation")
	}
}

func TestReserveFilterRequiresBothLabelsBeforeClearing(t *testing.T) {
	s := &reserve.State{Combinations: [][3]int{{1, 2, 3}, {4, 2, 3}}, Combination: 1, CompletedGroups: 1}
	for _, labels := range []reserveFilterLabels{{{1: "^old$"}}, {{4: "^new$"}}} {
		if nodes, err := reserveFilterOverride(s, labels); err == nil || nodes != nil {
			t.Fatalf("incomplete labels produced a click path: %v", nodes)
		}
	}
}

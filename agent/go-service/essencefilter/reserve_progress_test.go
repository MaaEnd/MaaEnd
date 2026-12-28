package essencefilter

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/matchapi"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reserve"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reservelog"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/jsonclean"
)

func reserveProgressTranslator(t *testing.T) func(string, ...any) string {
	t.Helper()
	catalog := make(map[string]string)
	for _, dir := range []string{"go-service", "interface"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "..", "assets", "locales", dir, "zh_cn.json"))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(jsonclean.Clean(data), &catalog); err != nil {
			t.Fatal(err)
		}
	}
	return func(key string, args ...any) string { return fmt.Sprintf(catalog[key], args...) }
}

func TestReserveProgressFromSelectedGroup(t *testing.T) {
	tr := reserveProgressTranslator(t)
	engine, err := matchapi.NewEngineFromDirWithLocale(filepath.Join("..", "..", "..", "assets", "data", "EssenceFilter"), "CN")
	if err != nil {
		t.Fatal(err)
	}
	pools, err := reservePoolIDs(engine.SkillPools())
	if err != nil {
		t.Fatal(err)
	}
	s, err := reserve.NewWithCount(pools, 815, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Apply(reserve.Event{Kind: reserve.NextGroup}); err != nil {
		t.Fatal(err)
	}
	buf := captureReserveLogs(t)
	st := &RunState{TaskID: 7, Reserve: s, trace: &reserveTrace{runID: "from-815"}}
	message := st.logReserveProgress(tr)
	if !strings.Contains(message, "0/26 组，当前第 815 组为 主能力提升 + 自然伤害提升 + 效益") {
		t.Fatalf("unexpected progress %q", message)
	}
	var fields struct {
		Start     int `json:"start_group"`
		Group     int `json:"group"`
		Completed int `json:"completed_groups"`
		Total     int `json:"total_groups"`
	}
	if err := json.Unmarshal(buf.Bytes(), &fields); err != nil || fields.Start != 815 || fields.Group != 815 || fields.Completed != 0 || fields.Total != 26 {
		t.Fatalf("unexpected progress log %s (%v)", buf, err)
	}
}

func TestReserveProgressIncludesEmptyGroups(t *testing.T) {
	tr := reserveProgressTranslator(t)
	buf := captureReserveLogs(t)
	s, err := reserve.NewWithCount([3][]int{{4, 2}, {2}, {6}}, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	st := &RunState{TaskID: 7, Reserve: s, trace: &reserveTrace{runID: "progress"}}
	for completed, want := range []string{
		"0/2 组，当前组合为 敏捷提升 + 攻击提升 + 强攻",
		"1/2 组，当前组合为 力量提升 + 攻击提升 + 强攻",
		"2/2 组",
	} {
		if _, err := s.Apply(reserve.Event{Kind: reserve.NextGroup}); err != nil {
			t.Fatal(err)
		}
		buf.Reset()
		message := st.logReserveProgress(tr)
		if !strings.HasSuffix(message, want) {
			t.Fatalf("unexpected progress %q, want suffix %q", message, want)
		}
		var fields struct {
			Completed int    `json:"completed_groups"`
			Total     int    `json:"total_groups"`
			Progress  string `json:"progress"`
		}
		if err := json.Unmarshal(buf.Bytes(), &fields); err != nil || fields.Completed != completed || fields.Total != 2 || fields.Progress != message {
			t.Fatalf("unexpected progress log %s (%v)", buf, err)
		}
		if _, matched, err := reservelog.Decode(buf.Bytes()); err != nil || matched {
			t.Fatalf("display progress was treated as a replay event: %s (%v)", buf, err)
		}
		if s.Complete {
			continue
		}
		if _, err := s.Apply(reserve.Event{Kind: reserve.NextGroup}); err == nil || s.CompletedGroups != completed {
			t.Fatal("advanced progress for an unfinished group")
		}
		for slot, confirmed := range s.FilterConfirmed {
			if !confirmed {
				if _, err := s.Apply(reserve.Event{Kind: reserve.FilterConfirmed, Slot: slot + 1}); err != nil {
					t.Fatal(err)
				}
			}
		}
		if _, err := s.Apply(reserve.Event{Kind: reserve.Count, Total: 0}); err != nil {
			t.Fatal(err)
		}
	}
}

package reservelog

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reserve"
)

func TestDecode(t *testing.T) {
	for _, line := range []string{
		"old plaintext log",
		`{"component":"EssenceReserve","message":"reserve completed"}`,
		`{"component":"other","reserve":{"event":"step"}}`,
	} {
		if _, matched, err := Decode([]byte(line)); matched || err != nil {
			t.Fatalf("matched unrelated log %s: %v", line, err)
		}
	}
	for _, line := range []string{
		`{"component":"EssenceReserve","reserve":{"event":"step","schema_version":1}}`,
		`{"component":"EssenceReserve","reserve":{"schema_version":99}}`,
		`{"component":"EssenceReserve","reserve":{`,
	} {
		if _, matched, err := Decode([]byte(line)); !matched || err == nil {
			t.Fatalf("accepted invalid log %s", line)
		}
	}
}

func TestRecordRoundTrip(t *testing.T) {
	r := Record{
		SchemaVersion: Version, RunID: "run", TaskID: 42, Seq: 2, Event: Step,
		Group: 1, Epoch: 2, Combination: [3]int{3, 4, 9},
		Observation: &reserve.Event{Kind: reserve.Count, Total: 0},
		Decision:    &reserve.Decision{Intent: reserve.CloseEmptyFilter, Reason: "empty_combination"},
	}
	body, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "pools") || strings.Contains(string(body), "start_group") || strings.Contains(string(body), "keep_count") {
		t.Fatalf("unexpected initialization data in a step: %s", body)
	}
	line := `{"component":"EssenceReserve","level":"debug","reserve":` + string(body) + `,"time":"example"}`
	got, found, err := Decode([]byte(line))
	if err != nil || !found || got.Observation == nil || got.Decision == nil ||
		*got.Observation != *r.Observation || *got.Decision != *r.Decision || got.Combination != r.Combination {
		t.Fatalf("round trip: got %+v, err=%v", got, err)
	}
}

func TestReadyOptions(t *testing.T) {
	line := `{"component":"EssenceReserve","reserve":{"schema_version":1,"run_id":"resume","seq":2,"event":"ready","groups":6,"start_group":4,"keep_count":2}}`
	r, found, err := Decode([]byte(line))
	if err != nil || !found || r.StartGroup != 4 || r.Groups != 6 || r.KeepCount != 2 {
		t.Fatalf("ready: got %+v, err=%v", r, err)
	}
}

func TestSelectedCopiesRoundTrip(t *testing.T) {
	levels := [3]int{1, 2, 1}
	items := []*reserve.Observation{
		{Cell: reserve.Cell{Position: reserve.Position{Row: 1, Col: 4}}, Score: 30, Resolved: &reserve.Item{Levels: levels}},
		{Cell: reserve.Cell{Position: reserve.Position{Row: 1, Col: 2}}, Score: 30, Resolved: &reserve.Item{Levels: levels}},
	}
	r := Record{SchemaVersion: Version, RunID: "run", Seq: 4, Event: Step, Winners: SelectedAll(items)}
	items[0].Cell.Position.Col = 8
	items[1].Resolved.Levels[1] = 6
	line, err := json.Marshal(map[string]any{"component": "EssenceReserve", "reserve": r})
	if err != nil {
		t.Fatal(err)
	}
	want := []Winner{{Row: 1, Col: 4, Score: 30, Levels: levels}, {Row: 1, Col: 2, Score: 30, Levels: levels}}
	got, found, err := Decode(line)
	if err != nil || !found || got.Winner != nil || !slices.Equal(got.Winners, want) {
		t.Fatalf("retained items: got %+v, err=%v", got, err)
	}
}

func TestRemainingEligibleRoundTrip(t *testing.T) {
	// Zero confirms the last eligible cell. Missing evidence cannot authorize
	// the same decisions when replaying an older or partial observation.
	for _, n := range []int{0, 1} {
		r := Record{
			SchemaVersion: Version, RunID: "run", Seq: 3, Event: Step,
			Observation: &reserve.Event{Kind: reserve.GridObserved, Grid: &reserve.Grid{RemainingEligible: &n}},
		}
		line, err := json.Marshal(map[string]any{"component": "EssenceReserve", "reserve": r})
		if err != nil {
			t.Fatal(err)
		}
		got, found, err := Decode(line)
		if err != nil || !found || got.Observation == nil || got.Observation.Grid == nil ||
			got.Observation.Grid.RemainingEligible == nil || *got.Observation.Grid.RemainingEligible != n {
			t.Fatalf("remaining_eligible=%d lost in %s: %v", n, line, err)
		}
	}
}

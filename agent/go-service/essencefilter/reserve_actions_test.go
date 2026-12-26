package essencefilter

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/matchapi"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reserve"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reservelog"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
)

func TestReserveInputs(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "assets", "tasks", "EssenceReserve.json"))
	if err != nil {
		t.Fatal(err)
	}
	var task struct {
		Task   []struct{ Option []string }
		Option map[string]struct {
			Inputs []struct {
				Name, Default, Verify string
				PipelineType          string `json:"pipeline_type"`
			}
			Override map[string]struct{ Attach EssenceFilterOptions } `json:"pipeline_override"`
		}
	}
	if err := json.Unmarshal(data, &task); err != nil {
		t.Fatal(err)
	}
	if len(task.Task) != 1 || !slices.Contains(task.Task[0].Option, "EssenceReserveStartGroup") ||
		!slices.Contains(task.Task[0].Option, "EssenceReserveKeepCount") {
		t.Fatal("expected both reserve options on the task")
	}
	opt := task.Option["EssenceReserveStartGroup"]
	if len(opt.Inputs) != 1 || opt.Inputs[0].Default != "" || opt.Inputs[0].PipelineType != "string" ||
		opt.Override["EssenceReserveInit"].Attach.ReserveStartGroup != "{"+opt.Inputs[0].Name+"}" ||
		opt.Override["EssenceReserveInit"].Attach.ReserveKeepCount != "" {
		t.Fatal("expected one blank-by-default input wired to the reserve init node")
	}
	verify := regexp.MustCompile(opt.Inputs[0].Verify)
	for raw, want := range map[string]int{
		"": 1, " \t ": 1, "1": 1, " 0815 ": 815, "839": 839, "840": 840,
		"0": 0, "841": 0, "-1": 0, "+1": 0, "1.5": 0, "8 15": 0, "etc": 0, "4294967297": 0,
	} {
		got, err := parseReserveStartGroup(raw, 840)
		if got != want || (err == nil) != (want != 0) || verify.MatchString(raw) != (want != 0) {
			t.Errorf("start %q yielded %d (%v), UI accepts=%t, want %d", raw, got, err, verify.MatchString(raw), want)
		}
	}
	keep := task.Option["EssenceReserveKeepCount"]
	if len(keep.Inputs) != 1 || keep.Inputs[0].Default != "1" || keep.Inputs[0].PipelineType != "string" ||
		keep.Override["EssenceReserveInit"].Attach.ReserveKeepCount != "{"+keep.Inputs[0].Name+"}" ||
		keep.Override["EssenceReserveInit"].Attach.ReserveStartGroup != "" {
		t.Fatal("expected a keep count defaulting to one without overriding the start group")
	}
	verify = regexp.MustCompile(keep.Inputs[0].Verify)
	for raw, want := range map[string]int{
		"": 1, " \t ": 1, "1": 1, " 002 ": 2, "3": 3, "2000": 2000, "999999999": 999_999_999,
		"0": 0, "00": 0, "-1": 0, "+2": 0, "1.5": 0, "1 2": 0, "two": 0, "1000000000": 0, "4294967297": 0,
	} {
		got, err := parseReserveKeepCount(raw)
		if got != want || (err == nil) != (want != 0) || verify.MatchString(raw) != (want != 0) {
			t.Errorf("keep count %q yielded %d (%v), UI accepts=%t, want %d", raw, got, err, verify.MatchString(raw), want)
		}
	}
}

func TestReserveInventoryThumbnailTimeoutStopsScan(t *testing.T) {
	buf := captureReserveLogs(t)
	st := startReserve(7, "EssenceReserveMain")
	st.Reserve = &reserve.State{Phase: reserve.Inventory, Epoch: 1}
	st.MatchEngine = &matchapi.Engine{}
	action := &EssenceReserveThumbResultAction{}
	buf.Reset()
	if action.Run(nil, &maa.CustomActionArg{TaskID: 7, CurrentTaskName: "EssenceReserveThumbTimeout"}) {
		t.Fatal("continued inventory scan without a confirmed thumbnail")
	}
	var events []string
	for _, line := range bytes.Split(bytes.TrimSpace(buf.Bytes()), []byte{'\n'}) {
		r, matched, err := reservelog.Decode(line)
		if err != nil {
			t.Fatal(err)
		}
		if matched {
			events = append(events, r.Event)
		}
	}
	if !slices.Equal(events, []string{reservelog.Feedback, reservelog.Failed}) {
		t.Fatalf("unexpected thumbnail timeout events %v", events)
	}
}

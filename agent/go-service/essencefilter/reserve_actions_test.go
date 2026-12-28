package essencefilter

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"testing"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/matchapi"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reserve"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reservelog"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/recogtarget"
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

type reserveTestNode struct {
	Action      json.RawMessage
	Next        any
	Recognition json.RawMessage
}

func loadReservePipeline(t *testing.T) map[string]reserveTestNode {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "assets", "resource", "pipeline", "EssenceReserve.json"))
	if err != nil {
		t.Fatal(err)
	}
	var pipeline map[string]reserveTestNode
	if err := json.Unmarshal(data, &pipeline); err != nil {
		t.Fatal(err)
	}
	return pipeline
}

func TestReserveFilterEntry(t *testing.T) {
	pipeline := loadReservePipeline(t)
	const next, open = "EssenceReserveNextCombination", "EssenceReserveOpenFilter"
	from, to, err := reserveRoute(next, reserveSteps[next].Kind, reserve.PrepareGroup)
	if err != nil || from != next || to != open || pipeline[next].Next != open || pipeline[open].Next != "EssenceReserveResetFilter" {
		t.Fatalf("unexpected filter entry %s -> %s (%v)", from, to, err)
	}
	for _, name := range []string{next, open} {
		guard, err := recogtarget.ParseNodeJSON(pipeline[name].Recognition)
		if err != nil || guard.Type != "And" || len(guard.AllOf) == 0 || string(guard.AllOf[0]) != `"__EssenceReserveInventoryVisible"` {
			t.Errorf("%s no longer waits for the inventory", name)
		}
	}
	reset, ok := pipeline["EssenceReserveResetFilter"].Next.([]any)
	if !ok || !slices.Equal(reset, []any{"EssenceReserveFilterSelect", "EssenceReserveFilterScroll"}) {
		t.Fatalf("unexpected filter route after reset %v", reset)
	}
	if pipeline["EssenceReserveFilterClear"].Next != "EssenceReserveFilterSelect" ||
		pipeline["EssenceReserveFilterSelect"].Next != "EssenceReserveFilterConfirm" {
		t.Fatal("broken clear/select/confirm chain")
	}
	inDialog, ok := pipeline["EssenceReserveNextEmptyCombination"].Next.([]any)
	if !ok || !slices.Equal(inDialog, []any{"EssenceReserveFilterClear", "EssenceReserveFilterScroll"}) ||
		pipeline["EssenceReserveCloseEmptyFilter"].Next != next {
		t.Fatalf("unexpected empty filter route %v", inDialog)
	}
	// FilterSelection 按从 1 开始的槽位编号查找标题匹配表达式。
	var heading struct {
		Param struct{ Expected []string }
	}
	if err := json.Unmarshal(pipeline["__EssenceReserveFilterHeadingOCR"].Recognition, &heading); err != nil ||
		!slices.Equal(heading.Param.Expected, []string{"^能力值$", "^属性$", "^系列技能$"}) {
		t.Fatalf("unexpected heading order %v (%v)", heading.Param.Expected, err)
	}
}

func TestReserveSharedDetailOCR(t *testing.T) {
	pipeline, overrides := loadReservePipeline(t), reserveDetailOverride()
	if len(overrides) != 5 {
		t.Fatalf("unexpected OCR overrides %v", overrides)
	}
	for _, suffix := range []string{"1", "1Level", "2", "2Level", "3", "3Level"} {
		name := "EssenceReserveCheckItemSlot" + suffix
		fields, err := recogtarget.ParseNodeJSON(pipeline[name].Recognition)
		if err != nil || fields.Type != "And" || fields.BoxIndex != 1 || len(fields.AllOf) != 2 {
			t.Fatalf("%s lost its OCR guard: %v", name, err)
		}
		guard := "__EssenceReserveInventoryVisible"
		if suffix == "1" {
			guard = "__EssenceReserveDetailUnequipped"
		}
		if string(fields.AllOf[0]) != fmt.Sprintf("%q", guard) {
			t.Errorf("%s must check %s", name, guard)
		}
		if suffix == "3Level" {
			var level struct {
				Recognition struct {
					Param struct {
						ROI       [4]int
						Threshold float64
					}
				}
			}
			if err := json.Unmarshal(fields.AllOf[1], &level); err != nil ||
				level.Recognition.Param.ROI != [4]int{1216, 330, 27, 22} || level.Recognition.Param.Threshold != 0.5 {
				t.Fatalf("%s must keep its own level crop and threshold", name)
			}
			continue
		}
		shared := "EssenceFilterCheckItemSlot" + suffix
		want := map[string]any{"recognition": map[string]any{"param": map[string]any{"threshold": 0.5}}}
		if string(fields.AllOf[1]) != fmt.Sprintf("%q", shared) || !reflect.DeepEqual(overrides[shared], want) {
			t.Errorf("%s must use %s with only the threshold raised", name, shared)
		}
	}
}

// 事件来自已校验的 Pipeline 节点。确认节点改名或跳转错误时，测试应在实际点击前发现问题。
func TestReservePipelineSteps(t *testing.T) {
	pipeline := loadReservePipeline(t)
	var count int
	var confirm bool
	for name, node := range pipeline {
		var action struct {
			Param struct {
				Name string `json:"custom_action"`
			}
		}
		if json.Unmarshal(node.Action, &action) != nil || action.Param.Name != "EssenceReserveStepAction" {
			continue
		}
		if name == "EssenceReserveFilterConfirm" {
			confirm = true
			continue
		}
		if _, ok := reserveSteps[name]; !ok {
			t.Fatalf("%s has no step", name)
		}
		count++
	}
	if !confirm || count != len(reserveSteps) || count != 8 {
		t.Fatalf("%d fixed steps for %d events, shared confirmation %v", count, len(reserveSteps), confirm)
	}
	if reserveSteps["EssenceReserveConfirmLocked"].Confirmation != "lock" ||
		reserveSteps["EssenceReserveConfirmDiscarded"].Confirmation != "discard" ||
		!reserveSteps["EssenceReserveAtTop"].AtTop || reserveSteps["EssenceReserveReadCount"].AtTop {
		t.Fatal("mark or return-to-top confirmation changed")
	}
}

package itemtransfer

import (
	"errors"
	"image"
	"image/color"
	"testing"

	maa "github.com/MaaXYZ/maa-framework-go/v4"
)

type fakeStableCtrlClickRuntime struct {
	stopping        bool
	frames          []image.Image
	captureErr      error
	captureCalls    int
	boxes           []maa.Rect
	hits            []bool
	recognizeErr    error
	recognizeFailAt int
	recognizeCalls  int
	clickResult     bool
	clickBoxes      []maa.Rect
}

func (f *fakeStableCtrlClickRuntime) Stopping() bool {
	return f.stopping
}

func (f *fakeStableCtrlClickRuntime) Capture() (image.Image, error) {
	f.captureCalls++
	if f.captureErr != nil {
		return nil, f.captureErr
	}
	if len(f.frames) == 0 {
		return nil, errors.New("no fake frame")
	}
	img := f.frames[0]
	f.frames = f.frames[1:]
	return img, nil
}

func (f *fakeStableCtrlClickRuntime) Recognize(string, image.Image) (maa.Rect, bool, error) {
	index := f.recognizeCalls
	f.recognizeCalls++
	if f.recognizeErr != nil && (f.recognizeFailAt == 0 || f.recognizeFailAt == f.recognizeCalls) {
		return maa.Rect{}, false, f.recognizeErr
	}
	if index >= len(f.boxes) || index >= len(f.hits) {
		return maa.Rect{}, false, errors.New("no fake recognition result")
	}
	return f.boxes[index], f.hits[index], nil
}

func (f *fakeStableCtrlClickRuntime) Click(box maa.Rect) bool {
	f.clickBoxes = append(f.clickBoxes, box)
	return f.clickResult
}

func stableTestFrame(fill color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 100; x++ {
			img.SetRGBA(x, y, fill)
		}
	}
	return img
}

func TestStableCtrlClickUsesRefreshedBoxAndOffsetDespitePixelNoise(t *testing.T) {
	frame := stableTestFrame(color.RGBA{R: 20, G: 30, B: 40, A: 255})
	verificationFrame := stableTestFrame(color.RGBA{R: 20, G: 30, B: 40, A: 255})
	verificationFrame.SetRGBA(45, 25, color.RGBA{R: 21, G: 31, B: 41, A: 255})
	runtime := &fakeStableCtrlClickRuntime{
		frames:      []image.Image{frame, verificationFrame},
		boxes:       []maa.Rect{{40, 20, 30, 30}, {40, 20, 30, 30}},
		hits:        []bool{true, true},
		clickResult: true,
	}
	params := stableCtrlClickParam{
		RecognitionNode: "ItemTransferFindForwardItemInRepo",
		TargetOffset:    []int{2, 3, -4, -6},
	}

	if !runStableCtrlClick(runtime, params) {
		t.Fatal("runStableCtrlClick() failed when two recognitions found the same cell")
	}
	want := maa.Rect{42, 23, 26, 24}
	if len(runtime.clickBoxes) != 1 || runtime.clickBoxes[0] != want {
		t.Fatalf("click boxes = %v, want [%v]", runtime.clickBoxes, want)
	}
	if runtime.captureCalls != 2 || runtime.recognizeCalls != 2 {
		t.Fatalf("capture/recognition calls = %d/%d, want 2/2", runtime.captureCalls, runtime.recognizeCalls)
	}
}

func TestStableCtrlClickSkipsMovedCellThenRelocates(t *testing.T) {
	frame := stableTestFrame(color.RGBA{A: 255})
	runtime := &fakeStableCtrlClickRuntime{
		frames: []image.Image{frame, frame, frame, frame},
		boxes: []maa.Rect{
			{10, 10, 20, 20},
			{20, 10, 20, 20},
			{40, 10, 20, 20},
			{40, 10, 20, 20},
		},
		hits:        []bool{true, true, true, true},
		clickResult: true,
	}
	params := stableCtrlClickParam{RecognitionNode: "find", TargetOffset: []int{1, 2, -2, -4}}

	if !runStableCtrlClick(runtime, params) {
		t.Fatal("runStableCtrlClick() did not recover on the second location attempt")
	}
	want := maa.Rect{41, 12, 18, 16}
	if len(runtime.clickBoxes) != 1 || runtime.clickBoxes[0] != want {
		t.Fatalf("click boxes = %v, want only refreshed box [%v]", runtime.clickBoxes, want)
	}
	if runtime.captureCalls != 4 || runtime.recognizeCalls != 4 {
		t.Fatalf("capture/recognition calls = %d/%d, want 4/4", runtime.captureCalls, runtime.recognizeCalls)
	}
}

func TestStableCtrlClickDoesNotClickWhenTargetDisappears(t *testing.T) {
	frame := stableTestFrame(color.RGBA{A: 255})
	runtime := &fakeStableCtrlClickRuntime{
		frames: []image.Image{frame, frame},
		boxes:  []maa.Rect{{}, {}},
		hits:   []bool{false, false},
	}

	if runStableCtrlClick(runtime, stableCtrlClickParam{RecognitionNode: "find"}) {
		t.Fatal("runStableCtrlClick() succeeded without a target")
	}
	if len(runtime.clickBoxes) != 0 || runtime.captureCalls != 2 || runtime.recognizeCalls != 2 {
		t.Fatalf("clicks/captures/recognitions = %d/%d/%d, want 0/2/2", len(runtime.clickBoxes), runtime.captureCalls, runtime.recognizeCalls)
	}
}

func TestStableCtrlClickDoesNotClickWhenTargetDisappearsDuringVerification(t *testing.T) {
	frame := stableTestFrame(color.RGBA{A: 255})
	runtime := &fakeStableCtrlClickRuntime{
		frames: []image.Image{frame, frame, frame, frame},
		boxes:  []maa.Rect{{10, 10, 20, 20}, {}, {10, 10, 20, 20}, {}},
		hits:   []bool{true, false, true, false},
	}

	if runStableCtrlClick(runtime, stableCtrlClickParam{RecognitionNode: "find"}) {
		t.Fatal("runStableCtrlClick() succeeded after the target disappeared during verification")
	}
	if len(runtime.clickBoxes) != 0 || runtime.captureCalls != 4 || runtime.recognizeCalls != 4 {
		t.Fatalf("clicks/captures/recognitions = %d/%d/%d, want 0/4/4", len(runtime.clickBoxes), runtime.captureCalls, runtime.recognizeCalls)
	}
}

func TestStableCtrlClickAbortsAfterRepeatedMovement(t *testing.T) {
	frame := stableTestFrame(color.RGBA{A: 255})
	runtime := &fakeStableCtrlClickRuntime{
		frames: []image.Image{frame, frame, frame, frame},
		boxes: []maa.Rect{
			{10, 10, 20, 20},
			{20, 10, 20, 20},
			{10, 10, 20, 20},
			{20, 10, 20, 20},
		},
		hits: []bool{true, true, true, true},
	}

	if runStableCtrlClick(runtime, stableCtrlClickParam{RecognitionNode: "find"}) {
		t.Fatal("runStableCtrlClick() succeeded despite repeated movement")
	}
	if len(runtime.clickBoxes) != 0 || runtime.recognizeCalls != stableCtrlClickMaxAttempts*2 {
		t.Fatalf("clicks/recognitions = %d/%d, want 0/%d", len(runtime.clickBoxes), runtime.recognizeCalls, stableCtrlClickMaxAttempts*2)
	}
}

func TestStableCtrlClickPropagatesCaptureAndRecognitionFailures(t *testing.T) {
	for _, tc := range []struct {
		name    string
		runtime *fakeStableCtrlClickRuntime
	}{
		{
			name: "capture",
			runtime: &fakeStableCtrlClickRuntime{
				captureErr: errors.New("capture failed"),
			},
		},
		{
			name: "first recognition",
			runtime: &fakeStableCtrlClickRuntime{
				frames:       []image.Image{stableTestFrame(color.RGBA{A: 255})},
				recognizeErr: errors.New("recognition failed"),
			},
		},
		{
			name: "second recognition",
			runtime: &fakeStableCtrlClickRuntime{
				frames:          []image.Image{stableTestFrame(color.RGBA{A: 255}), stableTestFrame(color.RGBA{A: 255})},
				boxes:           []maa.Rect{{10, 10, 20, 20}, {10, 10, 20, 20}},
				hits:            []bool{true, true},
				recognizeErr:    errors.New("recognition failed"),
				recognizeFailAt: 2,
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if runStableCtrlClick(tc.runtime, stableCtrlClickParam{RecognitionNode: "find"}) {
				t.Fatal("runStableCtrlClick() succeeded after an operational failure")
			}
			if len(tc.runtime.clickBoxes) != 0 {
				t.Fatalf("click boxes = %v, want none", tc.runtime.clickBoxes)
			}
		})
	}
}

func TestStableCtrlClickDoesNotRetryClickFailure(t *testing.T) {
	frame := stableTestFrame(color.RGBA{A: 255})
	runtime := &fakeStableCtrlClickRuntime{
		frames:      []image.Image{frame, frame},
		boxes:       []maa.Rect{{10, 10, 20, 20}, {10, 10, 20, 20}},
		hits:        []bool{true, true},
		clickResult: false,
	}

	if runStableCtrlClick(runtime, stableCtrlClickParam{RecognitionNode: "find"}) {
		t.Fatal("runStableCtrlClick() ignored click failure")
	}
	if len(runtime.clickBoxes) != 1 || runtime.recognizeCalls != 2 {
		t.Fatalf("clicks/recognitions = %d/%d, want 1/2", len(runtime.clickBoxes), runtime.recognizeCalls)
	}
}

func TestStableCtrlClickHonorsStopAndValidatesParams(t *testing.T) {
	runtime := &fakeStableCtrlClickRuntime{stopping: true}
	if runStableCtrlClick(runtime, stableCtrlClickParam{RecognitionNode: "find"}) {
		t.Fatal("runStableCtrlClick() ignored stop request")
	}
	if runtime.captureCalls != 0 {
		t.Fatalf("capture calls = %d, want 0", runtime.captureCalls)
	}

	for _, raw := range []string{
		`{`,
		`{}`,
		`{"recognition_node":" "}`,
		`{"recognition_node":"find","target_offset":[1,2]}`,
	} {
		if _, err := parseStableCtrlClickParam(raw); err == nil {
			t.Fatalf("parseStableCtrlClickParam(%q) accepted invalid input", raw)
		}
	}
	params, err := parseStableCtrlClickParam(`{"recognition_node":" find "}`)
	if err != nil || params.RecognitionNode != "find" || len(params.TargetOffset) != 0 {
		t.Fatalf("valid params = %+v, %v", params, err)
	}
}

func TestStableCtrlClickRejectsInvalidStableBox(t *testing.T) {
	frame := stableTestFrame(color.RGBA{A: 255})
	runtime := &fakeStableCtrlClickRuntime{
		frames: []image.Image{frame, frame},
		boxes:  []maa.Rect{{}, {}},
		hits:   []bool{true, true},
	}

	if runStableCtrlClick(runtime, stableCtrlClickParam{RecognitionNode: "find"}) {
		t.Fatal("runStableCtrlClick() accepted a zero-size recognition box")
	}
	if len(runtime.clickBoxes) != 0 || runtime.recognizeCalls != 2 {
		t.Fatalf("clicks/recognitions = %d/%d, want 0/2", len(runtime.clickBoxes), runtime.recognizeCalls)
	}
}

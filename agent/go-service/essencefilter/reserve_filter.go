package essencefilter

import (
	"encoding/json"
	"fmt"
	"image"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter/reserve"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
)

// EssenceReserveFilterSelectionRecognition verifies one complete filter category
// on a single frame. It never clicks or changes the selected options.
type EssenceReserveFilterSelectionRecognition struct{}

// EssenceReserveFilterConfirmAction records a selection verified by Pipeline.
type EssenceReserveFilterConfirmAction struct{}

var (
	_ maa.CustomRecognitionRunner = &EssenceReserveFilterSelectionRecognition{}
	_ maa.CustomActionRunner      = &EssenceReserveFilterConfirmAction{}
)

func (r *EssenceReserveFilterSelectionRecognition) Run(ctx *maa.Context, arg *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
	var params struct {
		Slot      int    `json:"slot"`
		Selection string `json:"selection"`
	}
	if json.Unmarshal([]byte(arg.CustomRecognitionParam), &params) != nil || params.Slot < 1 || params.Slot > 3 {
		return nil, false
	}
	miss := func(reason string) (*maa.CustomRecognitionResult, bool) {
		if trace := traceFor(arg.TaskID); trace != nil {
			trace.miss(arg.CurrentTaskName, fmt.Sprintf("filter_slot_%d_%s", params.Slot, reason))
		}
		return nil, false
	}
	st, err := reserveRun(arg.TaskID)
	if err != nil {
		return miss("no_run")
	}
	node, ok := reserveFilterOption(st.Reserve, params.Slot, params.Selection)
	if !ok {
		return miss("invalid_selection")
	}
	heading, reason := reserveFilterOCR(ctx, arg.Img, fmt.Sprintf("__EssenceReserveFilterSlot%dHeadingOCR", params.Slot), nil)
	if heading == nil {
		return miss("heading_" + reason)
	}
	region, ok := reserveFilterRegion(params.Slot, heading.Box)
	if !ok {
		return miss("partly_hidden") // A partly hidden category cannot prove exclusive selection.
	}
	target, reason := reserveFilterOCR(ctx, arg.Img, node, map[string]any{
		node: map[string]any{"recognition": map[string]any{"param": map[string]any{"roi": region}}},
	})
	if target == nil {
		return miss("target_" + reason)
	}
	const selectedNode = "__EssenceReserveFilterSelectedTemplate"
	detail, err := ctx.RunRecognition(selectedNode, arg.Img, map[string]any{
		selectedNode: map[string]any{"recognition": map[string]any{"param": map[string]any{"roi": region}}},
	})
	if err != nil || detail == nil || detail.Results == nil {
		return miss("selection_unavailable")
	}
	var selected []maa.Rect
	for _, result := range detail.Results.Filtered {
		if result == nil {
			continue
		}
		if match, ok := result.AsTemplateMatch(); ok && match != nil {
			selected = append(selected, match.Box)
		}
	}
	if !reserveFilterSelectionMatches(target.Box, selected, params.Selection != "empty") {
		return miss("selection_mismatch")
	}
	return &maa.CustomRecognitionResult{Box: target.Box, Detail: fmt.Sprintf(`{"slot":%d,"selection":%q}`, params.Slot, params.Selection)}, true
}

// A clear click must match the previous group's sole selection. Both the
// empty check and the final confirmation use the new option's localized OCR.
func reserveFilterOption(s *reserve.State, slot int, selection string) (string, bool) {
	if slot < 1 || slot > 3 || s.Combination < 0 || s.Combination >= len(s.Combinations) ||
		s.GroupComplete || s.Total >= 0 || s.FilterConfirmed[slot-1] {
		return "", false
	}
	index := s.Combination
	switch selection {
	case "previous":
		if s.CompletedGroups == 0 || index == 0 {
			return "", false
		}
		index--
	case "empty", "target":
	default:
		return "", false
	}
	return fmt.Sprintf("__EssenceReserveFilterSlot%dOption%dOCR", slot, s.Combinations[index][slot-1]), true
}

func reserveFilterOCR(ctx *maa.Context, img image.Image, node string, override any) (*maa.OCRResult, string) {
	detail, err := ctx.RunRecognition(node, img, override)
	if err != nil || detail == nil {
		return nil, "unavailable"
	}
	if !detail.Hit || detail.Results == nil || len(detail.Results.Filtered) == 0 {
		return nil, "missing"
	}
	if len(detail.Results.Filtered) != 1 {
		return nil, "not_unique"
	}
	if detail.Results.Filtered[0] == nil {
		return nil, "invalid"
	}
	result, ok := detail.Results.Filtered[0].AsOCR()
	if !ok || result == nil {
		return nil, "invalid"
	}
	return result, ""
}

// All option rows must fit between the dialog's fixed header and footer.
func reserveFilterRegion(slot int, heading maa.Rect) (maa.Rect, bool) {
	if slot < 1 || slot > 3 {
		return maa.Rect{}, false
	}
	rows := [...]int{2, 4, 5}
	first := heading[1] + heading[3]/2 + 46
	top, bottom := first-20, first+43*(rows[slot-1]-1)+20
	if top < 197 || bottom > 519 {
		return maa.Rect{}, false
	}
	return maa.Rect{232, top, 812, bottom - top}, true
}

func reserveFilterSelectionMatches(target maa.Rect, selected []maa.Rect, expected bool) bool {
	if !expected {
		return len(selected) == 0
	}
	if len(selected) != 1 || target[0] < 232 || target[0] >= 1044 {
		return false
	}
	column := (target[0] - 232) / 273
	mark := selected[0]
	return absReserveFilter(mark[0]+mark[2]/2-(475+273*column)) <= 7 &&
		absReserveFilter(mark[1]+mark[3]/2-(target[1]+target[3]/2)) <= 12
}

func absReserveFilter(value int) int {
	if value < 0 {
		return -value
	}
	return value
}

func (a *EssenceReserveFilterConfirmAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	var params struct {
		Slot int `json:"slot"`
	}
	if err := json.Unmarshal([]byte(arg.CustomActionParam), &params); err != nil || params.Slot < 1 || params.Slot > 3 {
		return reserveFailure(ctx, arg, fmt.Errorf("invalid filter confirmation slot %d", params.Slot))
	}
	return applyReserve(ctx, arg, reserve.Event{Kind: reserve.FilterConfirmed, Slot: params.Slot})
}

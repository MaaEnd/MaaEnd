package itemtransfer

import (
	"encoding/json"
	"fmt"
	"image"
	"strings"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/common/autoalt"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

const (
	stableCtrlClickComponent   = "ItemTransferStableCtrlClickAction"
	stableCtrlClickMaxAttempts = 2
)

type stableCtrlClickParam struct {
	RecognitionNode string `json:"recognition_node"`
	TargetOffset    []int  `json:"target_offset,omitempty"`
}

// ItemTransferStableCtrlClickAction relocates the selected item after the
// pipeline's stability wait and clicks only when two recognition passes resolve
// the target to the same cell.
type ItemTransferStableCtrlClickAction struct{}

var _ maa.CustomActionRunner = &ItemTransferStableCtrlClickAction{}

type stableCtrlClickRuntime interface {
	Stopping() bool
	Capture() (image.Image, error)
	Recognize(node string, img image.Image) (maa.Rect, bool, error)
	Click(box maa.Rect) bool
}

type maaStableCtrlClickRuntime struct {
	ctx        *maa.Context
	tasker     *maa.Tasker
	controller stableCtrlClickController
	arg        *maa.CustomActionArg
}

type stableCtrlClickController interface {
	PostScreencap() (*maa.Job, error)
	CacheImage() (image.Image, error)
}

func (r *maaStableCtrlClickRuntime) Stopping() bool {
	return r.tasker.Stopping()
}

func (r *maaStableCtrlClickRuntime) Capture() (image.Image, error) {
	job, err := r.controller.PostScreencap()
	if err != nil {
		return nil, err
	}
	if job == nil || !job.Wait().Success() {
		return nil, fmt.Errorf("screencap failed")
	}
	img, err := r.controller.CacheImage()
	if err != nil {
		return nil, err
	}
	if img == nil {
		return nil, fmt.Errorf("cached image is nil")
	}
	return img, nil
}

func (r *maaStableCtrlClickRuntime) Recognize(node string, img image.Image) (maa.Rect, bool, error) {
	detail, err := r.ctx.RunRecognition(node, img, nil)
	if err != nil {
		return maa.Rect{}, false, err
	}
	if detail == nil {
		return maa.Rect{}, false, fmt.Errorf("recognition returned no detail")
	}
	return detail.Box, detail.Hit, nil
}

func (r *maaStableCtrlClickRuntime) Click(box maa.Rect) bool {
	// AutoCtrlClickAction owns the platform-overridable key down, click and
	// guaranteed key-up sequence. Only replace the target resolved by Pipeline.
	refreshedArg := *r.arg
	refreshedArg.Box = box
	refreshedArg.CustomActionParam = ""
	return (&autoalt.AutoCtrlClickAction{}).Run(r.ctx, &refreshedArg)
}

// Run re-runs the existing IconRecognition node so task-specific item overrides
// remain effective, then reuses AutoCtrlClickAction with the refreshed box.
func (a *ItemTransferStableCtrlClickAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	if ctx == nil || arg == nil {
		log.Error().Str("component", stableCtrlClickComponent).Msg("action context or arg is nil")
		return false
	}
	params, err := parseStableCtrlClickParam(arg.CustomActionParam)
	if err != nil {
		log.Error().Err(err).Str("component", stableCtrlClickComponent).Msg("invalid action param")
		return false
	}
	tasker := ctx.GetTasker()
	if tasker == nil {
		log.Error().Str("component", stableCtrlClickComponent).Msg("tasker is nil")
		return false
	}
	controller := tasker.GetController()
	if controller == nil {
		log.Error().Str("component", stableCtrlClickComponent).Msg("controller is nil")
		return false
	}

	runtime := &maaStableCtrlClickRuntime{
		ctx:        ctx,
		tasker:     tasker,
		controller: controller,
		arg:        arg,
	}
	return runStableCtrlClick(runtime, params)
}

func parseStableCtrlClickParam(raw string) (stableCtrlClickParam, error) {
	var params stableCtrlClickParam
	if err := json.Unmarshal([]byte(raw), &params); err != nil {
		return params, err
	}
	params.RecognitionNode = strings.TrimSpace(params.RecognitionNode)
	if params.RecognitionNode == "" {
		return params, fmt.Errorf("recognition_node is required")
	}
	if len(params.TargetOffset) != 0 && len(params.TargetOffset) != 4 {
		return params, fmt.Errorf("target_offset must contain four integers")
	}
	return params, nil
}

func runStableCtrlClick(runtime stableCtrlClickRuntime, params stableCtrlClickParam) bool {
	for attempt := 1; attempt <= stableCtrlClickMaxAttempts; attempt++ {
		if runtime.Stopping() {
			return false
		}

		recognizedFrame, err := runtime.Capture()
		if err != nil {
			log.Error().Err(err).Str("component", stableCtrlClickComponent).Int("attempt", attempt).Msg("failed to capture recognition frame")
			return false
		}
		box, hit, err := runtime.Recognize(params.RecognitionNode, recognizedFrame)
		if err != nil {
			log.Error().Err(err).Str("component", stableCtrlClickComponent).Str("node", params.RecognitionNode).Int("attempt", attempt).Msg("failed to refresh item position")
			return false
		}
		if !hit {
			log.Warn().Str("component", stableCtrlClickComponent).Str("node", params.RecognitionNode).Int("attempt", attempt).Msg("target item disappeared before verification")
			continue
		}

		verificationFrame, err := runtime.Capture()
		if err != nil {
			log.Error().Err(err).Str("component", stableCtrlClickComponent).Int("attempt", attempt).Msg("failed to capture verification frame")
			return false
		}
		verificationBox, verificationHit, err := runtime.Recognize(params.RecognitionNode, verificationFrame)
		if err != nil {
			log.Error().Err(err).Str("component", stableCtrlClickComponent).Str("node", params.RecognitionNode).Int("attempt", attempt).Msg("failed to verify item position")
			return false
		}
		if !verificationHit {
			log.Warn().Str("component", stableCtrlClickComponent).Str("node", params.RecognitionNode).Int("attempt", attempt).Msg("target item disappeared during verification")
			continue
		}
		if verificationBox != box {
			log.Info().Str("component", stableCtrlClickComponent).Int("attempt", attempt).Interface("first_box", box).Interface("second_box", verificationBox).Msg("target item moved between recognition checks, skip clicking")
			continue
		}

		clickBox, err := offsetStableCtrlClickBox(verificationBox, params.TargetOffset)
		if err != nil {
			log.Error().Err(err).Str("component", stableCtrlClickComponent).Interface("box", verificationBox).Msg("invalid refreshed target box")
			return false
		}
		log.Info().Str("component", stableCtrlClickComponent).Int("attempt", attempt).Interface("recognition_box", verificationBox).Interface("click_box", clickBox).Msg("clicking item stable across two recognitions")
		return runtime.Click(clickBox)
	}

	log.Error().Str("component", stableCtrlClickComponent).Str("node", params.RecognitionNode).Int("attempts", stableCtrlClickMaxAttempts).Msg("item position did not stabilize across two recognitions, abort without clicking")
	return false
}

func offsetStableCtrlClickBox(box maa.Rect, offset []int) (maa.Rect, error) {
	if box.Width() <= 0 || box.Height() <= 0 {
		return maa.Rect{}, fmt.Errorf("recognition box has non-positive size")
	}
	if len(offset) == 0 {
		return box, nil
	}
	if len(offset) != 4 {
		return maa.Rect{}, fmt.Errorf("target_offset must contain four integers")
	}
	clickBox := maa.Rect{
		box[0] + offset[0],
		box[1] + offset[1],
		box[2] + offset[2],
		box[3] + offset[3],
	}
	if clickBox.Width() <= 0 || clickBox.Height() <= 0 {
		return maa.Rect{}, fmt.Errorf("click box has non-positive size")
	}
	return clickBox, nil
}

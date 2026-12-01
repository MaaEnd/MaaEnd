package expendable

import (
	"encoding/json"
	"image"
	"strings"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/recogtarget"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

const forEachActionName = "ForEach"

var _ maa.CustomActionRunner = &ForEachAction{}

// ForEachAction runs a Pipeline task once per candidate position on a stable layout.
type ForEachAction struct{}

type forEachParams struct {
	Candidate string `json:"candidate"`
	Task      string `json:"task"`
}

// Run implements maa.CustomActionRunner.
func (a *ForEachAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	if ctx == nil || arg == nil {
		return false
	}

	logger := log.With().Str("component", forEachActionName).Logger()
	var p forEachParams
	if err := json.Unmarshal([]byte(arg.CustomActionParam), &p); err != nil {
		logger.Error().Err(err).Msg("parse params failed")
		return false
	}
	p.Candidate = strings.TrimSpace(p.Candidate)
	p.Task = strings.TrimSpace(p.Task)
	if p.Candidate == "" || p.Task == "" || p.Task == arg.CurrentTaskName {
		logger.Error().Str("candidate", p.Candidate).Str("task", p.Task).Msg("invalid candidate or item task")
		return false
	}
	if _, err := ctx.GetNodeJSON(p.Task); err != nil {
		logger.Error().Err(err).Str("task", p.Task).Msg("get item task failed")
		return false
	}

	tasker := ctx.GetTasker()
	if tasker == nil {
		logger.Error().Msg("tasker unavailable")
		return false
	}
	ctrl := tasker.GetController()
	if ctrl == nil {
		logger.Error().Msg("controller unavailable")
		return false
	}

	var visited []image.Rectangle
	for !tasker.Stopping() {
		if !ctrl.PostScreencap().Wait().Success() {
			logger.Error().Msg("capture failed")
			return false
		}
		img, err := ctrl.CacheImage()
		if err != nil || img == nil {
			logger.Error().Err(err).Msg("read screenshot failed")
			return false
		}

		detail, err := ctx.RunRecognition(p.Candidate, img)
		if err != nil {
			logger.Error().Err(err).Str("candidate", p.Candidate).Msg("recognition failed")
			return false
		}
		if detail == nil || !detail.Hit {
			return true
		}
		selected, err := recogtarget.SelectDetail(ctx, p.Candidate, detail)
		if err != nil {
			logger.Error().Err(err).Str("candidate", p.Candidate).Msg("select candidate detail failed")
			return false
		}

		box, ok := nextUnvisitedBox(selected, visited)
		if !ok {
			return true
		}
		visited = append(visited, rect(box))

		// The entry's match box is available to the rest of the child Pipeline by node name.
		task, err := ctx.RunTask(p.Task, map[string]map[string]any{
			p.Task: {
				"recognition": "DirectHit",
				"roi":         box,
				"roi_offset":  maa.Rect{},
			},
		})
		if err != nil || task == nil || !task.Status.Success() {
			logger.Error().Err(err).Str("task", p.Task).Interface("box", box).Msg("item task failed")
			return false
		}
	}
	return false
}

func nextUnvisitedBox(detail *maa.RecognitionDetail, visited []image.Rectangle) (maa.Rect, bool) {
	if detail.Results != nil {
		for _, result := range detail.Results.Filtered {
			if box := resultBox(result); isUnvisited(box, visited) {
				return box, true
			}
		}
	}
	return detail.Box, isUnvisited(detail.Box, visited)
}

func resultBox(result *maa.RecognitionResult) maa.Rect {
	if result == nil {
		return maa.Rect{}
	}
	switch value := result.Value().(type) {
	case *maa.OCRResult:
		return value.Box
	case *maa.TemplateMatchResult:
		return value.Box
	case *maa.FeatureMatchResult:
		return value.Box
	case *maa.ColorMatchResult:
		return value.Box
	case *maa.NeuralNetworkClassifyResult:
		return value.Box
	case *maa.NeuralNetworkDetectResult:
		return value.Box
	case *maa.CustomRecognitionResult:
		return value.Box
	default:
		return maa.Rect{}
	}
}

func isUnvisited(box maa.Rect, visited []image.Rectangle) bool {
	if box[2] <= 0 || box[3] <= 0 {
		return false
	}
	current := rect(box)
	for _, old := range visited {
		if center(current).In(old) || center(old).In(current) {
			return false
		}
	}
	return true
}

func rect(box maa.Rect) image.Rectangle {
	return image.Rect(box[0], box[1], box[0]+box[2], box[1]+box[3])
}

func center(box image.Rectangle) image.Point {
	return box.Min.Add(image.Pt(box.Dx()/2, box.Dy()/2))
}

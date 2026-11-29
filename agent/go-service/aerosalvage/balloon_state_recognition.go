package aerosalvage

import (
	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

const aeroSalvageBalloonStateRecognitionName = "AeroSalvageBalloonStateRecognition"

var _ maa.CustomRecognitionRunner = &BalloonStateRecognition{}

// balloonCountLimit returns the initial count of the given balloon count node.
func balloonCountLimit(node string) (int, bool) {
	for _, config := range balloonConfigs {
		if config.CountNode == node {
			return config.Count, true
		}
	}
	return 0, false
}

// balloonCountWithinLimit reports whether the observed count can still be valid.
func balloonCountWithinLimit(node string, count int) bool {
	limit, ok := balloonCountLimit(node)
	return !ok || count <= limit
}

// balloonOnlyRecOverride turns off OCR detection for a single count node.
func balloonOnlyRecOverride(node string) map[string]any {
	return map[string]any{node: map[string]any{"only_rec": true}}
}

// BalloonStateRecognition reads the remaining count of every balloon slot involved in
// the placement plan. It hits only when all count digits are readable; the observed
// tuple is cached for ConfigureSwipeAction.
type BalloonStateRecognition struct{}

// Run recognizes the balloon state from the count digits of all plan slots.
func (r *BalloonStateRecognition) Run(ctx *maa.Context, arg *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
	if arg == nil || arg.Img == nil {
		log.Error().Str("component", aeroSalvageBalloonStateRecognitionName).Msg("custom recognition arg or image is nil")
		return nil, false
	}
	if len(balloonPlanSlots) == 0 {
		log.Warn().Str("component", aeroSalvageBalloonStateRecognitionName).Msg("no balloon plan slots to recognize")
		return nil, false
	}
	counts := make([]int, len(balloonPlanSlots))
	for i, node := range balloonPlanSlots {
		count, found, err := recognizeBalloonNumber(ctx, arg.Img, node, nil)
		if err != nil || !found || !balloonCountWithinLimit(node, count) {
			// 常规 OCR 可能被检测阶段裁切（例如把 1 读成 7），
			// 对方案内的活跃槽位再尝试一次 only_rec 直接识别。
			count, found, err = recognizeBalloonNumber(ctx, arg.Img, node, balloonOnlyRecOverride(node))
		}
		if err != nil {
			log.Warn().Err(err).Str("component", aeroSalvageBalloonStateRecognitionName).Str("step", "recognize balloon state").Msg("recognition failed")
			return nil, false
		}
		if !found {
			// 本识别的失败定义：OCR 读不到数字。
			log.Warn().Str("component", aeroSalvageBalloonStateRecognitionName).Str("count_node", node).Msg("balloon count digit is unreadable")
			return nil, false
		}
		if !balloonCountWithinLimit(node, count) {
			limit, _ := balloonCountLimit(node)
			log.Warn().
				Str("component", aeroSalvageBalloonStateRecognitionName).
				Str("count_node", node).
				Int("count", count).
				Int("initial_count", limit).
				Msg("balloon count exceeds initial count")
			return nil, false
		}
		counts[i] = count
	}
	balloonObservedState = counts
	log.Debug().
		Str("component", aeroSalvageBalloonStateRecognitionName).
		Ints("balloon_state", counts).
		Msg("balloon state recognized")
	return &maa.CustomRecognitionResult{Box: arg.Roi}, true
}

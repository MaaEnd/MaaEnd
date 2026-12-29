package aspectratio

import (
	"fmt"

	"github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

// 游戏按宽度降序排列。OCR 按从上到下匹配，选当前窗口能容纳的最大常用 16:9 档位。
func resolutionOptions(width, height int32) []string {
	var options []string
	for _, w := range []int32{7680, 5120, 3840, 3200, 2880, 2560, 2304, 2048, 1920, 1760, 1600, 1536, 1440, 1360, 1280} {
		h := w * 9 / 16
		if w == targetWidth || (w <= width && h <= height) {
			options = append(options, fmt.Sprintf("^%d[×xX]%d$", w, h))
		}
	}
	return options
}

// Tasker 事件没有 Context。在首个节点截图前消费标记，避免修复子任务再次触发自己。
func (c *AspectRatioChecker) OnNodePipelineNode(ctx *maa.Context, event maa.EventStatus, detail maa.NodePipelineNodeDetail) {
	if event != maa.EventStatusStarting {
		return
	}
	value, ok := c.pending.LoadAndDelete(detail.TaskID)
	if !ok {
		return
	}
	tasker := ctx.GetTasker()
	if tasker == nil {
		log.Error().Int64("task_id", detail.TaskID).Msg("Failed to get tasker from context")
		return
	}
	c.check(tasker, ctx, value.(maa.TaskerTaskDetail))
}

func adjustResolution(ctx *maa.Context, controller *maa.Controller, width, height int32) {
	// 窄屏按短边 720 缩放会把右上角菜单图标压得过小。仅在修复期间按宽度缩放。
	if width > height && width*9 < height*16 {
		if err := controller.SetScreenshot(maa.WithScreenshotTargetLongSide(targetWidth)); err != nil {
			log.Warn().Err(err).Msg("Failed to scale screenshot by window width")
		} else {
			defer func() {
				if err := controller.SetScreenshot(maa.WithScreenshotTargetShortSide(targetHeight)); err != nil {
					log.Warn().Err(err).Msg("Failed to restore screenshot scaling")
				}
			}()
		}
	}
	override := map[string]any{
		"AutoAdjustResolutionSelect": map[string]any{"expected": resolutionOptions(width, height)},
	}
	if _, err := ctx.RunTask("AutoAdjustResolution", override); err != nil {
		log.Warn().Err(err).Msg("Unable to finish adjusting game resolution")
	}
}

func (*AspectRatioChecker) OnNodeRecognitionNode(*maa.Context, maa.EventStatus, maa.NodeRecognitionNodeDetail) {
}
func (*AspectRatioChecker) OnNodeActionNode(*maa.Context, maa.EventStatus, maa.NodeActionNodeDetail) {
}
func (*AspectRatioChecker) OnNodeNextList(*maa.Context, maa.EventStatus, maa.NodeNextListDetail) {}
func (*AspectRatioChecker) OnNodeRecognition(*maa.Context, maa.EventStatus, maa.NodeRecognitionDetail) {
}
func (*AspectRatioChecker) OnNodeAction(*maa.Context, maa.EventStatus, maa.NodeActionDetail) {}

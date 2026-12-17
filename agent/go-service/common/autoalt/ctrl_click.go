package autoalt

import (
	"encoding/json"
	"image"
	"strings"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/pienv"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

const (
	autoCtrlClickKeyDownNode = "__AutoCtrlClickCtrlKeyDownAction"
	autoCtrlClickMouseNode   = "__AutoCtrlClickMouseClickAction"
	autoCtrlClickKeyUpNode   = "__AutoCtrlClickCtrlKeyUpAction"

	autoCtrlClickTouchDownNode              = "__AutoCtrlClickTouchDownAction"
	autoCtrlClickTouchOptionLeftDownNode    = "__AutoCtrlClickTouchOptionLeftDownAction"
	autoCtrlClickTouchOptionLeftUpNode      = "__AutoCtrlClickTouchOptionLeftUpAction"
	autoCtrlClickTouchOptionRightDownNode   = "__AutoCtrlClickTouchOptionRightDownAction"
	autoCtrlClickTouchOptionRightUpNode     = "__AutoCtrlClickTouchOptionRightUpAction"
	autoCtrlClickTouchOptionTopLeftDownNode = "__AutoCtrlClickTouchOptionTopLeftDownAction"
	autoCtrlClickTouchOptionTopLeftUpNode   = "__AutoCtrlClickTouchOptionTopLeftUpAction"
	autoCtrlClickTouchUpNode                = "__AutoCtrlClickTouchUpAction"

	// transferMenuBoundaryX 是仓库格子和背包格子的分界，用于判断长按转移菜单出现在哪一侧。
	transferMenuBoundaryX = 739
)

// AutoCtrlClickAction 通过可被平台资源覆盖的 Pipeline 子节点执行平台转移动作。
type AutoCtrlClickAction struct{}

var _ maa.CustomActionRunner = &AutoCtrlClickAction{}

// Run 对 Pipeline 已解析的目标框执行平台转移动作。
// 先按原逻辑执行 Ctrl+Click（Win32 实际点击，ADB 资源将子节点覆写为空动作），
// 再执行 Touch 子节点序列（Win32 为空动作，ADB 长按物品并选择“批量转移同类物品”）。
// ADB 类控制器从背包转移后，如果目标物品仍有剩余（例如批量转移留下了当前按住的那一组），
// 再对剩余物品执行一次同样的 Touch 转移。离开动作前始终尝试释放修饰键和按住的触摸点。
func (a *AutoCtrlClickAction) Run(ctx *maa.Context, arg *maa.CustomActionArg) bool {
	if ctx == nil || arg == nil {
		log.Error().Str("component", "AutoCtrlClickAction").Msg("modifier click action received nil context or arg")
		return false
	}

	if !runModifierClickActions(
		ctx,
		"AutoCtrlClickAction",
		autoCtrlClickKeyDownNode,
		autoCtrlClickMouseNode,
		autoCtrlClickKeyUpNode,
		arg.Box,
	) {
		return false
	}

	if !runTouchTransferActions(ctx, "AutoCtrlClickAction", arg.Box) {
		return false
	}

	if !shouldRetryBagTransfer(ctx, arg.Box) {
		return true
	}
	return retryBagTransferIfRemaining(ctx, arg.CurrentTaskName, arg.Box)
}

func runTouchTransferActions(ctx *maa.Context, component string, box maa.Rect) (success bool) {
	// 菜单出现在物品所在格子的对侧：仓库物品在左，菜单在右；背包物品在右，菜单在左。
	downNode, upNode := autoCtrlClickTouchOptionLeftDownNode, autoCtrlClickTouchOptionLeftUpNode
	if box[0]+box.Width()/2 < transferMenuBoundaryX {
		downNode, upNode = autoCtrlClickTouchOptionRightDownNode, autoCtrlClickTouchOptionRightUpNode
	}
	return runTouchTransferSequence(ctx, component, box, downNode, upNode)
}

func runTouchTransferSequence(ctx *maa.Context, component string, box maa.Rect, downNode, upNode string) (success bool) {
	defer func() {
		if !runPipelineAction(ctx, component, autoCtrlClickTouchUpNode, maa.Rect{}) {
			success = false
		}
	}()

	if !runPipelineAction(ctx, component, autoCtrlClickTouchDownNode, box) {
		return false
	}

	if !runPipelineAction(ctx, component, downNode, maa.Rect{}) {
		return false
	}
	return runPipelineAction(ctx, component, upNode, maa.Rect{})
}

// shouldRetryBagTransfer 只在触摸控制器处理背包侧物品，且物品位于背包网格时启用重试。
func shouldRetryBagTransfer(ctx *maa.Context, box maa.Rect) bool {
	if box[0]+box.Width()/2 < transferMenuBoundaryX {
		return false
	}
	tasker := ctx.GetTasker()
	if tasker == nil {
		return false
	}
	ctrl := tasker.GetController()
	if ctrl == nil {
		return false
	}
	return pienv.IsAdbLikeControllerType(pienv.ResolveControllerKind(ctrl))
}

func retryBagTransferIfRemaining(ctx *maa.Context, nodeName string, box maa.Rect) bool {
	targetNode, ok := extractActionTargetNode(ctx, nodeName)
	if !ok {
		log.Warn().
			Str("component", "AutoCtrlClickAction").
			Str("node", nodeName).
			Msg("transfer node has no target node, skip residual transfer retry")
		return true
	}
	img, err := currentScreenImage(ctx)
	if err != nil {
		log.Warn().
			Err(err).
			Str("component", "AutoCtrlClickAction").
			Str("node", nodeName).
			Msg("failed to capture screen after transfer, skip residual transfer retry")
		return true
	}
	detail, err := ctx.RunRecognition(targetNode, img, nil)
	if err != nil || detail == nil || !detail.Hit {
		return true
	}
	log.Info().
		Str("component", "AutoCtrlClickAction").
		Str("node", nodeName).
		Str("target", targetNode).
		Interface("box", detail.Box).
		Msg("transfer target still present after batch transfer, retry with remaining item")
	return runTouchTransferSequence(
		ctx,
		"AutoCtrlClickAction",
		centerTransferBox(detail.Box),
		autoCtrlClickTouchOptionTopLeftDownNode,
		autoCtrlClickTouchOptionTopLeftUpNode,
	)
}

// centerTransferBox 把识别到的整格框收缩为中心小框，避免长按落在格子边缘而无法唤起物品菜单。
func centerTransferBox(box maa.Rect) maa.Rect {
	const (
		targetWidth  = 28
		targetHeight = 30
	)
	width := box.Width()
	height := box.Height()
	if width > targetWidth {
		box[0] += (width - targetWidth) / 2
		box[2] = targetWidth
	}
	if height > targetHeight {
		box[1] += (height - targetHeight) / 2
		box[3] = targetHeight
	}
	return box
}

// extractActionTargetNode 从当前节点的 action 定义里取出 target 指向的节点名。
func extractActionTargetNode(ctx *maa.Context, nodeName string) (string, bool) {
	if nodeName == "" {
		return "", false
	}
	raw, err := ctx.GetNodeJSON(nodeName)
	if err != nil {
		return "", false
	}
	var payload any
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return "", false
	}
	return findTargetNodeName(payload)
}

func findTargetNodeName(value any) (string, bool) {
	switch typed := value.(type) {
	case map[string]any:
		if target, ok := typed["target"].(string); ok &&
			target != "" && !strings.HasPrefix(target, "[") {
			return target, true
		}
		for _, child := range typed {
			if target, ok := findTargetNodeName(child); ok {
				return target, true
			}
		}
	case []any:
		for _, child := range typed {
			if target, ok := findTargetNodeName(child); ok {
				return target, true
			}
		}
	}
	return "", false
}

func currentScreenImage(ctx *maa.Context) (image.Image, error) {
	ctrl := ctx.GetTasker().GetController()
	if job, err := ctrl.PostScreencap(); err == nil {
		job.Wait()
	}
	return ctrl.CacheImage()
}

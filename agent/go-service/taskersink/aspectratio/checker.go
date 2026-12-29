package aspectratio

import (
	"fmt"
	"math"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/gamesetting"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/i18n"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/maafocus"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/pienv"
	"github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

const (
	// Target aspect ratio: 16:9
	targetRatio = 16.0 / 9.0
	// Tolerance for aspect ratio comparison (±2%)
	tolerance    = 0.02
	targetWidth  = 1280
	targetHeight = 720
)

// AspectRatioChecker checks if the device resolution is 16:9 before task execution
type AspectRatioChecker struct {
	pending sync.Map // task ID -> maa.TaskerTaskDetail
}

type resolutionReader func() (int32, int32, error)

// OnTaskerTask handles tasker task events
func (c *AspectRatioChecker) OnTaskerTask(tasker *maa.Tasker, event maa.EventStatus, detail maa.TaskerTaskDetail) {
	// Only check on task starting
	if event != maa.EventStatusStarting {
		c.pending.Delete(detail.TaskID)
		return
	}

	if detail.Entry == "MaaTaskerPostStop" {
		// Ignore post-stop events to avoid redundant checks
		log.Debug().Msg("Received PostStop event, skipping aspect ratio check")
		return
	}

	// Agent 的 Tasker 事件不阻塞原任务。先记录入口，在首个节点的同步回调里检查并修复。
	if kind := pienv.ControllerKind(); hasLocalGameSetting() && (kind == pienv.ControllerKindWin32 || kind == pienv.ControllerKindUnknown) {
		c.pending.Store(detail.TaskID, detail)
		return
	}
	c.check(tasker, nil, detail)
}

func (c *AspectRatioChecker) check(tasker *maa.Tasker, ctx *maa.Context, detail maa.TaskerTaskDetail) {
	log.Debug().
		Int64("task_id", detail.TaskID).
		Str("entry", detail.Entry).
		Msg("Checking aspect ratio before task execution")

	// Get controller from tasker
	controller := tasker.GetController()
	if controller == nil {
		log.Error().Msg("Failed to get controller from tasker")
		return
	}

	width, height, ok := readResolutionWithRetry(controller)
	if !ok {
		log.Error().
			Int32("width", width).
			Int32("height", height).
			Msg("Resolution still too small after max retries, skipping aspect ratio check")
		return
	}

	log.Debug().
		Int32("width", width).
		Int32("height", height).
		Msg("Got resolution")

	isADBController := false
	controlType, controllerTypeSource, controlErr := resolveControllerType(controller)
	controllerDisplay := displayController(pienv.ControllerName(), controlType)
	if controlErr != nil {
		log.Warn().
			Err(controlErr).
			Int64("task_id", detail.TaskID).
			Str("entry", detail.Entry).
			Str("controller_name", pienv.ControllerName()).
			Str("controller_type_from_pi", pienv.ControllerType()).
			Int32("width", width).
			Int32("height", height).
			Msg("Failed to detect controller type, falling back to aspect ratio check")
	} else {
		// 触控类控制器（ADB / PlayCover / 原生安卓）都按 1280×720 使用：PlayCover 在
		// docs/zh_cn/users/playcover.md 里被要求设成该分辨率，原生安卓的触控空间也是 720p，
		// 所以三者统一走精确分辨率检查，不能只与 adb 比较。
		isADBController = pienv.IsAdbLikeControllerType(controlType)
		log.Debug().
			Int64("task_id", detail.TaskID).
			Str("entry", detail.Entry).
			Str("controller_name", pienv.ControllerName()).
			Str("controller_type", controlType).
			Str("controller_type_source", controllerTypeSource).
			Bool("is_adb_controller", isADBController).
			Int32("width", width).
			Int32("height", height).
			Msg("Detected controller type for aspect ratio check")
	}

	if isADBController {
		requirement := i18n.T("tasker.aspect_ratio_warning.requirement_exact", targetWidth, targetHeight)
		log.Debug().
			Int64("task_id", detail.TaskID).
			Str("entry", detail.Entry).
			Str("controller_name", pienv.ControllerName()).
			Str("controller_type", controlType).
			Str("requirement", "exact_resolution").
			Str("target_resolution", requirement).
			Str("mode", "adb_exact_resolution").
			Int32("width", width).
			Int32("height", height).
			Int("target_width", targetWidth).
			Int("target_height", targetHeight).
			Msg("Using exact resolution check for ADB controller")

		if int(width) == targetWidth && int(height) == targetHeight {
			log.Debug().
				Int64("task_id", detail.TaskID).
				Str("entry", detail.Entry).
				Str("controller_name", pienv.ControllerName()).
				Str("controller_type", controlType).
				Str("requirement", "exact_resolution").
				Str("target_resolution", requirement).
				Int32("width", width).
				Int32("height", height).
				Str("mode", "adb_exact_resolution").
				Msg("resolution check passed")
			return
		}

		log.Error().
			Int64("task_id", detail.TaskID).
			Str("entry", detail.Entry).
			Str("controller_name", pienv.ControllerName()).
			Str("controller_type", controlType).
			Str("requirement", "exact_resolution").
			Str("target_resolution", requirement).
			Bool("stop_task", true).
			Int32("width", width).
			Int32("height", height).
			Int("target_width", targetWidth).
			Int("target_height", targetHeight).
			Str("mode", "adb_exact_resolution").
			Msg("resolution check failed")
		c.stopWithWarning(tasker, controllerDisplay, int(width), int(height), requirement)
		return
	}

	aspectRatioOK, minResolutionOK, resolutionOK, scaledW, scaledH := isNonADBResolutionOK(width, height)

	log.Debug().
		Int64("task_id", detail.TaskID).
		Str("entry", detail.Entry).
		Str("controller_name", pienv.ControllerName()).
		Str("controller_type", controlType).
		Str("requirement", "aspect_ratio_min_resolution").
		Str("mode", "aspect_ratio_min_resolution").
		Int32("width", width).
		Int32("height", height).
		Int("scaled_width", scaledW).
		Int("scaled_height", scaledH).
		Int("target_width", targetWidth).
		Int("target_height", targetHeight).
		Bool("aspect_ratio_ok", aspectRatioOK).
		Bool("min_resolution_ok", minResolutionOK).
		Float64("target_ratio", targetRatio).
		Msg("Using aspect ratio and minimum resolution check for non-ADB controller")

	if !resolutionOK {
		recheckedWidth, recheckedHeight, recheckedOK := trySwitchFullscreenToWindowedAndRecheck(controller, detail, width, height)
		if recheckedOK {
			return
		}
		width = recheckedWidth
		height = recheckedHeight
		if ctx != nil && controlType == pienv.ControllerKindWin32 {
			adjustResolution(ctx, controller, width, height)
			if tasker.Stopping() {
				return
			}
			if w, h, err := controller.GetResolution(); err == nil {
				width, height = w, h
			} else {
				log.Warn().Err(err).
					Int64("task_id", detail.TaskID).
					Str("entry", detail.Entry).
					Msg("Failed to read resolution after adjustment")
			}
		}
		aspectRatioOK, minResolutionOK, resolutionOK, scaledW, scaledH = isNonADBResolutionOK(width, height)
		if resolutionOK {
			return
		}
		actualRatio := calculateAspectRatio(int(width), int(height))
		log.Error().
			Int64("task_id", detail.TaskID).
			Str("entry", detail.Entry).
			Str("controller_name", pienv.ControllerName()).
			Str("controller_type", controlType).
			Str("requirement", "aspect_ratio_min_resolution").
			Bool("stop_task", true).
			Int32("width", width).
			Int32("height", height).
			Int("scaled_width", scaledW).
			Int("scaled_height", scaledH).
			Int("target_width", targetWidth).
			Int("target_height", targetHeight).
			Bool("aspect_ratio_ok", aspectRatioOK).
			Bool("min_resolution_ok", minResolutionOK).
			Float64("actual_ratio", actualRatio).
			Float64("target_ratio", targetRatio).
			Str("mode", "aspect_ratio_min_resolution").
			Msg("resolution check failed")
		if !hasLocalGameSetting() {
			c.stopWithWarning(tasker, controllerDisplay, int(width), int(height), i18n.T("tasker.aspect_ratio_warning.requirement_ratio"))
		} else if fullScreen, _ := gamesetting.GetVideoFullScreen(); fullScreen == 1 {
			c.stopWithWarning(tasker, controllerDisplay, int(width), int(height), i18n.T("tasker.aspect_ratio_warning.full_screen_illegal"))
		} else {
			registryWidth, wErr := gamesetting.GetVideoResolutionWidth()
			registryHeight, hErr := gamesetting.GetVideoResolutionHeight()
			if wErr == nil && hErr == nil && registryWidth > 0 && registryHeight > 0 &&
				(int(width) != int(registryWidth) || int(height) != int(registryHeight)) {
				c.stopWithWarning(tasker, controllerDisplay, int(width), int(height), i18n.T("tasker.aspect_ratio_warning.requirement_ratio_window_mismatch"))
			} else {
				c.stopWithWarning(tasker, controllerDisplay, int(width), int(height), i18n.T("tasker.aspect_ratio_warning.requirement_ratio"))
			}
		}
		return
	}

	if c.stopIfFullscreenIllegal(tasker, controllerDisplay, detail) {
		return
	}

	log.Debug().
		Int64("task_id", detail.TaskID).
		Str("entry", detail.Entry).
		Str("controller_name", pienv.ControllerName()).
		Str("controller_type", controlType).
		Str("requirement", "aspect_ratio_min_resolution").
		Int32("width", width).
		Int32("height", height).
		Int("scaled_width", scaledW).
		Int("scaled_height", scaledH).
		Int("target_width", targetWidth).
		Int("target_height", targetHeight).
		Bool("aspect_ratio_ok", aspectRatioOK).
		Bool("min_resolution_ok", minResolutionOK).
		Str("mode", "aspect_ratio_min_resolution").
		Msg("resolution check passed")
}

// GetResolution 返回的是上一张截图的原始尺寸。入口节点多为 DirectHit，不会自行截图，
// 因此每次检查都先截一张，避免用户改完分辨率后仍按旧图判断。
func readResolutionWithRetry(controller *maa.Controller) (int32, int32, bool) {
	const maxRetries = 20
	var width, height int32
	for i := 0; i < maxRetries; i++ {
		if job, err := controller.PostScreencap(); err != nil || !job.Wait().Success() {
			log.Debug().
				Int("attempt", i+1).
				Msg("Screencap failed, retrying")
			if i+1 < maxRetries {
				time.Sleep(time.Second)
			}
			continue
		}

		var err error
		width, height, err = controller.GetResolution()
		if err == nil && width > 100 && height > 100 {
			return width, height, true
		}
		if err != nil {
			log.Debug().
				Err(err).
				Int("attempt", i+1).
				Msg("Failed to get resolution after screencap, retrying")
		} else {
			log.Debug().
				Int32("width", width).
				Int32("height", height).
				Int("attempt", i+1).
				Msg("Resolution too small, window may not be ready yet, retrying...")
		}
		if i+1 < maxRetries {
			time.Sleep(time.Second)
		}
	}
	return width, height, false
}

func isNonADBResolutionOK(width, height int32) (bool, bool, bool, int, int) {
	w, h := int(width), int(height)
	aspectRatioOK := isAspectRatio16x9(w, h)
	minResolutionOK := isAtLeastTargetResolution(w, h)

	// 需要严格支持缩放后1280x720，例如1360×768缩放后是1275×720会识别异常
	var scaledW, scaledH int
	if w > 0 && h > 0 {
		if w > h {
			scaledW = int(math.Round(float64(targetHeight) * float64(w) / float64(h)))
			scaledH = targetHeight
		} else {
			scaledW = targetHeight
			scaledH = int(math.Round(float64(targetHeight) * float64(h) / float64(w)))
		}
	}
	scaledOK := (scaledW == targetWidth && scaledH == targetHeight) ||
		(scaledW == targetHeight && scaledH == targetWidth)

	return aspectRatioOK, minResolutionOK, aspectRatioOK && minResolutionOK && scaledOK, scaledW, scaledH
}

// hasLocalGameSetting 本机是否有游戏客户端的设置可读：仅 Windows，且 CloudWeb 的游戏跑在云端。
func hasLocalGameSetting() bool {
	return runtime.GOOS == "windows" && !pienv.IsCloudWebController()
}

func trySwitchFullscreenToWindowedAndRecheck(controller *maa.Controller, detail maa.TaskerTaskDetail, width, height int32) (int32, int32, bool) {
	if !hasLocalGameSetting() {
		log.Debug().
			Int64("task_id", detail.TaskID).
			Str("entry", detail.Entry).
			Str("goos", runtime.GOOS).
			Str("controller_name", pienv.ControllerName()).
			Msg("Skip Alt+Enter without local game setting")
		return width, height, false
	}

	fullScreen, err := gamesetting.GetVideoFullScreen()
	if err != nil {
		log.Warn().
			Err(err).
			Int64("task_id", detail.TaskID).
			Str("entry", detail.Entry).
			Msg("Failed to read fullscreen setting, skip Alt+Enter")
		return width, height, false
	}
	if fullScreen != 1 {
		log.Debug().
			Int64("task_id", detail.TaskID).
			Str("entry", detail.Entry).
			Uint32("video_full_screen", fullScreen).
			Msg("Game is not fullscreen, skip Alt+Enter")
		return width, height, false
	}

	log.Info().
		Int64("task_id", detail.TaskID).
		Str("entry", detail.Entry).
		Int32("width", width).
		Int32("height", height).
		Msg("Game is fullscreen with invalid resolution, sending Alt+Enter to switch to windowed mode")

	readResolution, err := sendAltEnterWindows(controller)
	if err != nil {
		log.Warn().
			Err(err).
			Int64("task_id", detail.TaskID).
			Str("entry", detail.Entry).
			Msg("Failed to send Alt+Enter, skip resolution recheck")
		return width, height, false
	}
	log.Debug().
		Int64("task_id", detail.TaskID).
		Str("entry", detail.Entry).
		Msg("Alt+Enter completed, waiting for fullscreen toggle to settle")
	time.Sleep(500 * time.Millisecond)

	return recheckResolutionAfterFullscreenToggle(readResolution, detail, width, height)
}

func recheckResolutionAfterFullscreenToggle(readResolution resolutionReader, detail maa.TaskerTaskDetail, oldWidth, oldHeight int32) (int32, int32, bool) {
	width := oldWidth
	height := oldHeight

	if readResolution == nil {
		log.Warn().
			Int64("task_id", detail.TaskID).
			Str("entry", detail.Entry).
			Msg("Resolution reader is unavailable during Alt+Enter recheck")
		return width, height, false
	}

	recheckedWidth, recheckedHeight, err := readResolution()
	if err != nil {
		log.Warn().
			Err(err).
			Int64("task_id", detail.TaskID).
			Str("entry", detail.Entry).
			Msg("Failed to get resolution during Alt+Enter recheck")
		return width, height, false
	}

	width = recheckedWidth
	height = recheckedHeight
	aspectRatioOK, minResolutionOK, resolutionOK, scaledW, scaledH := isNonADBResolutionOK(width, height)
	log.Debug().
		Int64("task_id", detail.TaskID).
		Str("entry", detail.Entry).
		Int32("width", width).
		Int32("height", height).
		Int("scaled_width", scaledW).
		Int("scaled_height", scaledH).
		Bool("aspect_ratio_ok", aspectRatioOK).
		Bool("min_resolution_ok", minResolutionOK).
		Msg("Rechecked resolution after Alt+Enter")

	if resolutionOK {
		log.Info().
			Int64("task_id", detail.TaskID).
			Str("entry", detail.Entry).
			Int32("width", width).
			Int32("height", height).
			Msg("Resolution check passed after Alt+Enter, continuing task")
		return width, height, true
	}

	return width, height, false
}

func sendAltEnterWindows(controller *maa.Controller) (resolutionReader, error) {
	return sendAltEnterWindowsImpl(controller)
}

var sendAltEnterWindowsImpl = func(*maa.Controller) (resolutionReader, error) {
	return nil, fmt.Errorf("Alt+Enter is only supported on Windows")
}

// stopIfFullscreenIllegal 在 PC 全屏时校验游戏设置里的分辨率。
// 全屏截图是显示器尺寸，不能代表游戏内分辨率；读不到注册表时交给截图检测。
func (c *AspectRatioChecker) stopIfFullscreenIllegal(tasker *maa.Tasker, controllerDisplay string, detail maa.TaskerTaskDetail) bool {
	if !hasLocalGameSetting() {
		return false
	}

	fullscreen, err := gamesetting.IsVideoFullScreen()
	if err != nil {
		log.Warn().
			Err(err).
			Int64("task_id", detail.TaskID).
			Str("entry", detail.Entry).
			Msg("Failed to read fullscreen game setting, falling back to screenshot check")
		return false
	}
	if !fullscreen {
		return false
	}

	width, err := gamesetting.GetResolvedVideoResolutionWidth()
	if err != nil {
		log.Warn().
			Err(err).
			Int64("task_id", detail.TaskID).
			Str("entry", detail.Entry).
			Msg("Failed to read game setting resolution width, falling back to screenshot check")
		return false
	}
	height, err := gamesetting.GetResolvedVideoResolutionHeight()
	if err != nil {
		log.Warn().
			Err(err).
			Int64("task_id", detail.TaskID).
			Str("entry", detail.Entry).
			Msg("Failed to read game setting resolution height, falling back to screenshot check")
		return false
	}

	aspectRatioOK, minResolutionOK, resolutionOK, scaledW, scaledH := isNonADBResolutionOK(int32(width), int32(height))
	log.Debug().
		Int64("task_id", detail.TaskID).
		Str("entry", detail.Entry).
		Uint32("width", width).
		Uint32("height", height).
		Int("scaled_width", scaledW).
		Int("scaled_height", scaledH).
		Bool("aspect_ratio_ok", aspectRatioOK).
		Bool("min_resolution_ok", minResolutionOK).
		Msg("Checked fullscreen game setting resolution")
	if resolutionOK {
		return false
	}

	log.Error().
		Int64("task_id", detail.TaskID).
		Str("entry", detail.Entry).
		Bool("stop_task", true).
		Uint32("width", width).
		Uint32("height", height).
		Int("scaled_width", scaledW).
		Int("scaled_height", scaledH).
		Bool("aspect_ratio_ok", aspectRatioOK).
		Bool("min_resolution_ok", minResolutionOK).
		Msg("fullscreen game setting resolution check failed")
	c.stopWithWarning(tasker, controllerDisplay, int(width), int(height), i18n.T("tasker.aspect_ratio_warning.full_screen_setting_ratio"))
	return true
}

func (c *AspectRatioChecker) stopWithWarning(tasker *maa.Tasker, controllerDisplay string, width, height int, followUpLines ...string) {
	maafocus.PrintLargeContentTrimNewline(
		i18n.RenderHTML("tasker.aspect_ratio_warning", buildWarningData(controllerDisplay, width, height, followUpLines...)),
	)
	tasker.PostStop()
}

// resolveControllerType 返回归一化后的控制器类别及其来源。
// PI_CONTROLLER 优先；缺失或类型未知时回退到 controller.GetInfo()——PI 协议允许 Client
// 省略变量，少了兜底会把 ADB 控制器当成未知/桌面端，从而放行 1600×900 这类桌面分辨率。
// controller 必须是本回调里已取得并向下传递的那个（见编码规范「回调里的句柄怎么用」）。
func resolveControllerType(controller *maa.Controller) (string, string, error) {
	if kind := pienv.ControllerKind(); kind != pienv.ControllerKindUnknown {
		return kind, "pi_env", nil
	}
	if kind := pienv.ResolveControllerKind(controller); kind != pienv.ControllerKindUnknown {
		return kind, "controller_info", nil
	}
	return "unknown", "unavailable", fmt.Errorf("controller type unavailable from both PI_CONTROLLER and controller.GetInfo()")
}

// isAspectRatio16x9 checks if the given dimensions are approximately 16:9
// This handles both landscape (16:9) and portrait (9:16) orientations
func isAspectRatio16x9(width, height int) bool {
	if width <= 0 || height <= 0 {
		return false
	}

	ratio := calculateAspectRatio(width, height)

	// Check if ratio is within tolerance of 16:9
	return math.Abs(ratio-targetRatio) <= targetRatio*tolerance
}

func isAtLeastTargetResolution(width, height int) bool {
	if width <= 0 || height <= 0 {
		return false
	}

	longSide := max(width, height)
	shortSide := min(width, height)
	targetLongSide := max(targetWidth, targetHeight)
	targetShortSide := min(targetWidth, targetHeight)

	return longSide >= targetLongSide && shortSide >= targetShortSide
}

// calculateAspectRatio calculates the aspect ratio, always returning the larger/smaller ratio
// This normalizes both landscape and portrait orientations
func calculateAspectRatio(width, height int) float64 {
	w := float64(width)
	h := float64(height)

	// Always return wider/narrower to normalize orientation
	if w > h {
		return w / h
	}
	return h / w
}

func buildWarningData(controllerDisplay string, width, height int, followUpLines ...string) map[string]any {
	lines := make([]string, 0, len(followUpLines))
	for _, line := range followUpLines {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	return map[string]any{
		"ControllerType":    controllerDisplay,
		"CurrentResolution": fmt.Sprintf("%dx%d", width, height),
		"FollowUpLines":     lines,
	}
}

func displayController(name, controllerType string) string {
	typeLabel := displayControllerType(controllerType)
	if name == "" {
		if typeLabel == "" {
			return "unknown"
		}
		return typeLabel
	}
	if typeLabel == "" || strings.EqualFold(name, typeLabel) {
		return name
	}
	return fmt.Sprintf("%s (%s)", name, typeLabel)
}

func displayControllerType(controllerType string) string {
	switch controllerType {
	case pienv.ControllerKindAdb:
		return "ADB"
	case pienv.ControllerKindWin32:
		return "Win32"
	case pienv.ControllerKindLinux:
		return "Linux"
	case pienv.ControllerKindMacOS:
		return "macOS"
	case pienv.ControllerKindPlayCover:
		return "PlayCover"
	default:
		return controllerType
	}
}

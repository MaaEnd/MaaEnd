package windowocclusion

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/i18n"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/maafocus"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

const componentName = "WindowOcclusion"

// hitBlacklist 按命中测试判定：适合带全屏透明画布的叠加层，只有真正拦截点击时才算遮挡。
// 暂时停用，改为任意进程拦截点击都算遮挡。
// var hitBlacklist = []string{
// 	"wuwatappo.exe",           // 鸣潮桌宠
// 	"LenovoAppStore.exe",      // 联想应用商店
// 	"avpui.exe",               // 卡巴斯基
// 	"BaiduNetdiskUnite.exe",   // 百度网盘
// 	"TX Mascot.exe",           // 华硕天选姬
// 	"QMBootTimeOptimizer.exe", // 腾讯电脑管家开机优化
// 	"WiseTurbo.exe",           // Wise Care 365
// 	"explorer.exe",            // Windows 任务栏、资源管理器窗口
// }

// overlapBlacklist 按窗口矩形重叠判定，进程名不区分大小写：适合窗口大小即内容大小、锁定后可穿透点击的窗口。
var overlapBlacklist = []string{
	"QQMusic.exe",    // QQ 音乐桌面歌词
	"cloudmusic.exe", // 网易云音乐桌面歌词
}

// WindowOcclusionRecognition 分别用命中测试和窗口矩形重叠查找遮挡游戏的其他进程窗口，
// 所属进程名写入日志；有窗口拦截点击，或重叠窗口在黑名单内时命中，并弹窗提示命中的进程名。
type WindowOcclusionRecognition struct{}

var _ maa.CustomRecognitionRunner = (*WindowOcclusionRecognition)(nil)

func (r *WindowOcclusionRecognition) Run(ctx *maa.Context, _ *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
	hwnd := controllerHwnd(ctx)
	if hwnd == 0 {
		return nil, false
	}

	hitProcesses, overlapping, err := findOccluders(hwnd)
	if err != nil {
		log.Warn().
			Err(err).
			Str("component", componentName).
			Msg("failed to find occluding windows")
		return nil, false
	}
	points := map[string]int{}
	for _, p := range hitProcesses {
		points[p]++
	}
	slices.Sort(overlapping)
	overlapping = slices.Compact(overlapping)
	log.Info().
		Str("component", componentName).
		Any("points", points).
		Strs("overlapping", overlapping).
		Msg("occluding windows")

	var hits []string
	for p := range points {
		// if inList(hitBlacklist, p) {
		hits = append(hits, p)
		// }
	}
	for _, p := range overlapping {
		if inList(overlapBlacklist, p) {
			hits = append(hits, p)
		}
	}
	slices.Sort(hits)
	hits = slices.Compact(hits)
	if len(hits) == 0 {
		return nil, false
	}
	maafocus.PrintModal(ctx, i18n.T("windowocclusion.detected", strings.Join(hits, i18n.Separator())))

	detail, _ := json.Marshal(map[string]any{"processes": hits})
	return &maa.CustomRecognitionResult{
		Box:    maa.Rect{0, 0, 1, 1},
		Detail: string(detail),
	}, true
}

func inList(list []string, name string) bool {
	return slices.ContainsFunc(list, func(b string) bool { return strings.EqualFold(name, b) })
}

// RecognizeWindowVisible 判断当前控制器绑定的窗口是否存在且可见。
func RecognizeWindowVisible(ctx *maa.Context, arg *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
	if !isWindowVisible(controllerHwnd(ctx)) {
		return nil, false
	}
	return &maa.CustomRecognitionResult{Box: arg.Roi}, true
}

func controllerHwnd(ctx *maa.Context) uintptr {
	if ctx == nil {
		return 0
	}
	tasker := ctx.GetTasker()
	if tasker == nil {
		return 0
	}
	ctrl := tasker.GetController()
	if ctrl == nil {
		return 0
	}
	infoStr, err := ctrl.GetInfo()
	if err != nil {
		return 0
	}
	var info struct {
		HWnd uint64 `json:"hwnd"`
	}
	if err := json.Unmarshal([]byte(infoStr), &info); err != nil {
		return 0
	}
	return uintptr(info.HWnd)
}

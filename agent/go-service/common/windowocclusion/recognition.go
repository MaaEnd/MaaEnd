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

// blacklist 为会触发识别命中的进程名，不区分大小写。
var blacklist = []string{
	"QQMusic.exe",    // QQ 音乐桌面歌词
	"cloudmusic.exe", // 网易云音乐桌面歌词
	"wuwatappo.exe",  // 鸣潮桌宠
}

// WindowOcclusionRecognition 对游戏客户区做命中测试，查找会拦截点击的其他进程窗口，
// 所属进程名写入日志；仅当其中有黑名单进程时命中，并弹窗提示命中的进程名。
type WindowOcclusionRecognition struct{}

var _ maa.CustomRecognitionRunner = (*WindowOcclusionRecognition)(nil)

func (r *WindowOcclusionRecognition) Run(ctx *maa.Context, _ *maa.CustomRecognitionArg) (*maa.CustomRecognitionResult, bool) {
	hwnd := controllerHwnd(ctx)
	if hwnd == 0 {
		return nil, false
	}

	processes, err := findOccluders(hwnd)
	if err != nil {
		log.Warn().
			Err(err).
			Str("component", componentName).
			Msg("failed to find occluding windows")
		return nil, false
	}
	points := map[string]int{}
	for _, p := range processes {
		points[p]++
	}
	log.Info().
		Str("component", componentName).
		Any("points", points).
		Msg("occluding windows")

	slices.Sort(processes)
	processes = slices.Compact(processes)
	var hits []string
	for _, p := range processes {
		if slices.ContainsFunc(blacklist, func(b string) bool { return strings.EqualFold(p, b) }) {
			hits = append(hits, p)
		}
	}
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

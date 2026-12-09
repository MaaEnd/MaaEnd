package captureuid

import (
	"fmt"
	"regexp"
	"strings"
	"sync"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/gamesetting"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/pienv"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

const component = "captureuid"

// 掩码保留 UID 原长度，只把第 4–6 位换成 xxx。
const (
	maskStart = 3
	maskFill  = "xxx"
)

// OutputType 表示 CaptureUid 捕获结果的输出格式。
type OutputType string

const (
	// OutputTypeMasked 输出第 4–6 位换成 xxx 的账号标识（默认）。
	OutputTypeMasked OutputType = "masked"
	// OutputTypeRaw 输出原始 UID 数字。
	OutputTypeRaw OutputType = "raw"
)

var (
	// capturedUid 缓存 OCR 或注册表得到的原始 UID 数字；未捕获或失败时为空字符串。
	capturedUid   string
	capturedUidMu sync.Mutex
	uidGeneration uint64

	uidDigitRe = regexp.MustCompile(`\d+`)
)

// Capture 捕获玩家 UID，并按 outputType 返回格式化结果。
// 本地 Win32 控制器从注册表读取；云游戏网页版（CloudWeb）及其他控制器使用 OCR 流程。
func Capture(ctx *maa.Context, ctrl *maa.Controller, useCache, stayOnCurrentScreen, allowUnknown bool, outputType OutputType) (string, error) {
	if useCache {
		if uid := GetCachedUID(outputType); uid != "" {
			log.Debug().Str("component", component).Str("uid", safeUIDForLog(uid, outputType)).
				Str("output_type", string(outputType)).Msg("returning cached uid")
			return uid, nil
		}
	}

	typ := controllerType(ctrl)
	if typ == "" {
		return captureErr(allowUnknown, "cannot determine controller type")
	}
	if !useRegistryUID(typ) {
		return captureByOCR(ctx, ctrl, typ, stayOnCurrentScreen, allowUnknown, outputType)
	}

	raw, err := gamesetting.GetCachedUID()
	if err != nil {
		return captureErr(allowUnknown, "gamesetting GetCachedUID failed: %w", err)
	}
	return cacheAndFormat(ctx, raw, allowUnknown, outputType)
}

// useRegistryUID 仅本地 Win32 客户端从注册表读 UID；CloudWeb 本机没有游戏客户端，走 OCR。
func useRegistryUID(ctrlKind string) bool {
	return ctrlKind == pienv.ControllerKindWin32 && !pienv.IsCloudWebController()
}

// controllerType 返回归一化后的控制器类别（见 pienv.ControllerKind*）。
// PI_CONTROLLER 缺失时回退到 controller.GetInfo()：PI 协议允许 Client 省略变量，
// 少了这层兜底会让 ADB 控制器误走 OCR 流程。ctrl 由调用方传入，本函数不自己取句柄。
func controllerType(ctrl *maa.Controller) string {
	return pienv.ResolveControllerKind(ctrl)
}

func captureByOCR(ctx *maa.Context, ctrl *maa.Controller, ctrlKind string, stayOnCurrentScreen, allowUnknown bool, outputType OutputType) (string, error) {
	raw, err := readUIDByOCR(ctx, ctrl, ctrlKind, stayOnCurrentScreen, allowUnknown)
	if err != nil || !IsValidRawUID(raw) {
		return raw, err
	}
	return cacheAndFormat(ctx, raw, allowUnknown, outputType)
}

// Observe reads identity without publishing OCR noise into the shared login-session cache.
func Observe(ctx *maa.Context, ctrl *maa.Controller, outputType OutputType) (string, error) {
	var raw string
	var err error
	typ := controllerType(ctrl)
	if useRegistryUID(typ) {
		raw, err = gamesetting.GetCachedUID()
	} else {
		raw, err = readUIDByOCR(ctx, ctrl, typ, true, false)
	}
	if err != nil {
		return "", err
	}
	if !IsValidRawUID(raw) {
		return "", fmt.Errorf("unverified account identity")
	}
	runRawUIDHooks(ctx, raw)
	return formatUID(raw, outputType)
}

func readUIDByOCR(ctx *maa.Context, ctrl *maa.Controller, ctrlKind string, stayOnCurrentScreen, allowUnknown bool) (string, error) {
	if ctx == nil || ctrl == nil {
		return captureErr(allowUnknown, "OCR capture requires context and controller")
	}
	if !stayOnCurrentScreen {
		if _, err := ctx.RunTask("SceneEnterMenuOperationalManual"); err != nil {
			return captureErr(allowUnknown, "failed to navigate to SceneEnterMenuOperationalManual: %w", err)
		}
	}

	if job, err := ctrl.PostScreencap(); err == nil {
		job.Wait()
	}
	img, err := ctrl.CacheImage()
	if err != nil || img == nil {
		return captureErr(allowUnknown, "screenshot failed: %w", err)
	}
	// 移动端 UID 在安全区内；PC 端更靠左，需开检测
	roi, onlyRec := maa.Rect{60, 690, 155, 25}, true
	if !pienv.IsAdbLikeControllerType(ctrlKind) {
		roi, onlyRec = maa.Rect{0, 688, 215, 32}, false
	}
	param := maa.OCRParam{
		ROI:      maa.NewTargetRect(roi),
		Expected: []string{".*"},
		OnlyRec:  onlyRec,
		OrderBy:  maa.OCROrderByLength,
	}
	detail, err := ctx.RunRecognitionDirect(maa.RecognitionTypeOCR, &param, img)
	if err != nil || detail == nil || !detail.Hit {
		return captureErr(allowUnknown, "uid OCR miss")
	}
	digits := extractAllDigits(bestOCRText(detail))
	if !IsValidRawUID(digits) {
		return captureErr(allowUnknown, "uid digit count %d not in [8,12]", len(digits))
	}
	return digits, nil
}

func cacheAndFormat(ctx *maa.Context, raw string, allowUnknown bool, outputType OutputType) (string, error) {
	if !IsValidRawUID(raw) {
		return captureErr(allowUnknown, "uid is not a valid 8-12 digit uid (len=%d)", len(raw))
	}
	capturedUidMu.Lock()
	if capturedUid != raw {
		uidGeneration++
	}
	capturedUid = raw
	capturedUidMu.Unlock()
	runRawUIDHooks(ctx, raw)
	uid, err := formatUID(raw, outputType)
	if err != nil {
		return captureErr(allowUnknown, "format uid: %w", err)
	}
	log.Info().Str("component", component).Str("uid", safeUIDForLog(uid, outputType)).Str("output_type", string(outputType)).Msg("captured uid")
	return uid, nil
}

// ClearCache clears the cached UID (thread-safe).
func ClearCache() {
	capturedUidMu.Lock()
	capturedUid = ""
	uidGeneration++
	capturedUidMu.Unlock()
	log.Info().Str("component", component).Msg("uid cache cleared")
}

// CacheGeneration changes when a different UID is observed or the login session is cleared.
func CacheGeneration() uint64 {
	capturedUidMu.Lock()
	defer capturedUidMu.Unlock()
	return uidGeneration
}

// GetCachedUID 返回最近捕获的原始 UID 按 outputType 转换后的结果（线程安全）。
// 无缓存时返回空字符串；非法 outputType 记录错误并返回空字符串。
func GetCachedUID(outputType OutputType) string {
	capturedUidMu.Lock()
	defer capturedUidMu.Unlock()
	uid, err := formatUID(capturedUid, outputType)
	if err != nil {
		log.Error().Err(err).Str("component", component).Str("output_type", string(outputType)).Msg("GetCachedUID: format failed")
		return ""
	}
	return uid
}

// IsValidRawUID reports whether uid is a raw 8–12 digit game UID or web roleId.
// CaptureUid and ZiplineImport share this check so a value accepted on one side can
// always be converted to the same account identity on the other.
func IsValidRawUID(uid string) bool {
	if len(uid) < 8 || len(uid) > 12 {
		return false
	}
	for i := 0; i < len(uid); i++ {
		if uid[i] < '0' || uid[i] > '9' {
			return false
		}
	}
	return true
}

// AccountIDFromRawUID validates a raw UID / roleId and returns the masked account identity.
// CaptureUid (in-game UID) and ZiplineImport (web roleId) derive the same identity for the
// same account on any device, so records can be copied between installations.
func AccountIDFromRawUID(uid string) (string, error) {
	if !IsValidRawUID(uid) {
		return "", fmt.Errorf("raw uid must be 8-12 digits")
	}
	return maskUID(uid), nil
}

// formatUID 将原始 UID 数字按 outputType 转换为输出格式。
// masked 把第 4–6 位换成 xxx；raw 原样返回；空字符串与 "unknown" 在所有模式下原样透传。
func formatUID(raw string, outputType OutputType) (string, error) {
	switch outputType {
	case OutputTypeMasked, OutputTypeRaw:
	default:
		return "", fmt.Errorf("unsupported output_type %q, want masked|raw", outputType)
	}
	if raw == "" || raw == "unknown" {
		return raw, nil
	}
	if outputType == OutputTypeMasked {
		return maskUID(raw), nil
	}
	return raw, nil
}

// IsAccountID 判断 id 是否为 AccountIDFromRawUID 产出的掩码标识：8–12 位，第 4–6 位为 xxx，其余为数字。
func IsAccountID(id string) bool {
	if len(id) < 8 || len(id) > 12 || id[maskStart:maskStart+len(maskFill)] != maskFill {
		return false
	}
	for _, c := range id[:maskStart] + id[maskStart+len(maskFill):] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// maskUID 把第 4–6 位换成 xxx，其余位原样保留；长度不足 7 位时原样返回。
// 结果会直接用作文件名，打码字符不能用 Windows 文件名不允许的 *。
func maskUID(uid string) string {
	if len(uid) <= maskStart+len(maskFill) {
		return uid
	}
	return uid[:maskStart] + maskFill + uid[maskStart+len(maskFill):]
}

func safeUIDForLog(uid string, outputType OutputType) string {
	if outputType == OutputTypeRaw {
		return maskUID(uid)
	}
	return uid
}

// normalizeOutputType 校验并规范化 output_type 参数；空字符串按 masked 处理。
func normalizeOutputType(s string) (OutputType, error) {
	if s == "" {
		return OutputTypeMasked, nil
	}
	ot := OutputType(s)
	switch ot {
	case OutputTypeMasked, OutputTypeRaw:
		return ot, nil
	default:
		return "", fmt.Errorf("unsupported output_type %q, want masked|raw", s)
	}
}

func bestOCRText(detail *maa.RecognitionDetail) string {
	if detail == nil || detail.Results == nil {
		return ""
	}
	if detail.Results.Best != nil {
		if o, ok := detail.Results.Best.AsOCR(); ok {
			return strings.TrimSpace(o.Text)
		}
	}
	for _, r := range detail.Results.Filtered {
		if r == nil {
			continue
		}
		if o, ok := r.AsOCR(); ok {
			return strings.TrimSpace(o.Text)
		}
	}
	return ""
}

func extractAllDigits(s string) string {
	parts := uidDigitRe.FindAllString(s, -1)
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p)
	}
	return b.String()
}

func captureErr(allowUnknown bool, format string, args ...any) (string, error) {
	err := fmt.Errorf(format, args...)
	if allowUnknown {
		log.Warn().Str("component", component).Str("reason", err.Error()).Msg("uid capture failed, returning unknown")
		return "unknown", nil
	}
	return "", err
}

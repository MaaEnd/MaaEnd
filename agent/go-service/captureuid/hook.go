package captureuid

import maa "github.com/MaaXYZ/maa-framework-go/v4"

// RawUIDHook 在 Capture / Observe 读到合法原始 UID 后、返回结果前同步调用。
// 各模块拿到账号标识之前，钩子一定已经跑完；ctx 可能为 nil。
type RawUIDHook func(ctx *maa.Context, raw string)

var rawUIDHook RawUIDHook

// OnRawUIDResolved 设置读到原始 UID 时调用的钩子，需在 registerAll 中、任务开始前调用。
func OnRawUIDResolved(hook RawUIDHook) {
	rawUIDHook = hook
}

func runRawUIDHook(ctx *maa.Context, raw string) {
	if rawUIDHook != nil {
		rawUIDHook(ctx, raw)
	}
}

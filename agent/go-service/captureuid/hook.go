package captureuid

import (
	"sync"

	maa "github.com/MaaXYZ/maa-framework-go/v4"
)

// RawUIDHook 在 Capture / Observe 读到合法原始 UID 后、返回结果前同步调用。
// 各模块拿到账号标识之前，钩子一定已经跑完；ctx 可能为 nil。
type RawUIDHook func(ctx *maa.Context, raw string)

var (
	rawUIDHooksMu sync.Mutex
	rawUIDHooks   []RawUIDHook
)

// OnRawUIDResolved 注册一个读到原始 UID 时调用的钩子。
func OnRawUIDResolved(hook RawUIDHook) {
	rawUIDHooksMu.Lock()
	defer rawUIDHooksMu.Unlock()
	rawUIDHooks = append(rawUIDHooks, hook)
}

func runRawUIDHooks(ctx *maa.Context, raw string) {
	rawUIDHooksMu.Lock()
	hooks := append([]RawUIDHook(nil), rawUIDHooks...)
	rawUIDHooksMu.Unlock()
	for _, hook := range hooks {
		hook(ctx, raw)
	}
}

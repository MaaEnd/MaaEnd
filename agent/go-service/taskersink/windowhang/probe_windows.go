//go:build windows

package windowhang

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	wmNull          = 0x0000
	smtoAbortIfHung = 0x0002
)

var (
	user32                  = windows.NewLazySystemDLL("user32.dll")
	procIsWindow            = user32.NewProc("IsWindow")
	procSendMessageTimeoutW = user32.NewProc("SendMessageTimeoutW")
)

// probeWindow 向窗口发送 WM_NULL，返回窗口处理该消息花费的时间。
// alive 为 false 表示窗口已不存在；responded 为 false 表示超时或窗口已被系统判定为挂起。
func probeWindow(hwnd uintptr) (elapsed time.Duration, responded bool, alive bool) {
	if ret, _, _ := procIsWindow.Call(hwnd); ret == 0 {
		return 0, false, false
	}

	var result uintptr
	start := time.Now()
	ret, _, _ := procSendMessageTimeoutW.Call(
		hwnd,
		wmNull,
		0,
		0,
		smtoAbortIfHung,
		uintptr(probeTimeout.Milliseconds()),
		uintptr(unsafe.Pointer(&result)),
	)
	return time.Since(start), ret != 0, true
}

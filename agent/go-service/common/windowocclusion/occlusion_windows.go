//go:build windows

package windowocclusion

import (
	"fmt"
	"path/filepath"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	gaRoot     = 2
	gwHwndPrev = 3
	// GetWindow 循环遍历时窗口可能被销毁，限制次数防止死循环
	maxWindows = 1024
	// 在游戏客户区内按 gridCols x gridRows 均匀取点做命中测试
	gridCols = 64
	gridRows = 36
	// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2
	dpiAwarenessContextPerMonitorAwareV2 = ^uintptr(3)
)

var (
	user32                           = windows.NewLazySystemDLL("user32.dll")
	procWindowFromPoint              = user32.NewProc("WindowFromPoint")
	procGetAncestor                  = user32.NewProc("GetAncestor")
	procGetWindow                    = user32.NewProc("GetWindow")
	procIsIconic                     = user32.NewProc("IsIconic")
	procGetWindowRect                = user32.NewProc("GetWindowRect")
	procGetClientRect                = user32.NewProc("GetClientRect")
	procClientToScreen               = user32.NewProc("ClientToScreen")
	procSetThreadDpiAwarenessContext = user32.NewProc("SetThreadDpiAwarenessContext")
)

// findOccluders 返回两路检测结果：
// hits 为在游戏客户区内取点做命中测试时拦截点击的其他进程名，每个被拦截的点各一条，
// 命中测试遵循系统的点击规则，可穿透窗口和分层窗口的透明像素不会被计入；
// overlapping 为沿 Z 序在游戏窗口之上、且与游戏客户区重叠的可见窗口所属进程名。
func findOccluders(gameHwnd uintptr) (hits []string, overlapping []string, err error) {
	// 线程级 DPI 设置需固定在同一个系统线程上，保证坐标统一为物理像素
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer setDPIAware()()

	game := windows.HWND(gameHwnd)
	gameRect, ok := clientScreenRect(game)
	if !ok {
		return nil, nil, fmt.Errorf("failed to get game client rect")
	}
	var gamePid uint32
	if _, err := windows.GetWindowThreadProcessId(game, &gamePid); err != nil {
		return nil, nil, fmt.Errorf("GetWindowThreadProcessId: %w", err)
	}

	width := gameRect.Right - gameRect.Left
	height := gameRect.Bottom - gameRect.Top
	seen := map[uint32]string{}
	for row := range int32(gridRows) {
		for col := range int32(gridCols) {
			x := gameRect.Left + (2*col+1)*width/(2*gridCols)
			y := gameRect.Top + (2*row+1)*height/(2*gridRows)
			hit, _, _ := procWindowFromPoint.Call(uintptr(uint32(x)) | uintptr(uint32(y))<<32)
			if hit == 0 {
				continue
			}
			root, _, _ := procGetAncestor.Call(hit, gaRoot)
			if root == 0 || isCloaked(windows.HWND(root)) {
				continue
			}
			var pid uint32
			if _, err := windows.GetWindowThreadProcessId(windows.HWND(root), &pid); err != nil || pid == gamePid {
				continue
			}
			name, ok := seen[pid]
			if !ok {
				name = processName(pid)
				seen[pid] = name
			}
			hits = append(hits, name)
		}
	}

	hwnd := game
	for range maxWindows {
		prev, _, _ := procGetWindow.Call(uintptr(hwnd), gwHwndPrev)
		if prev == 0 {
			break
		}
		hwnd = windows.HWND(prev)

		if !windows.IsWindowVisible(hwnd) || isIconic(hwnd) || isCloaked(hwnd) {
			continue
		}
		var pid uint32
		if _, err := windows.GetWindowThreadProcessId(hwnd, &pid); err != nil || pid == gamePid {
			continue
		}
		var rect windows.Rect
		if ret, _, _ := procGetWindowRect.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&rect))); ret == 0 || !intersects(rect, gameRect) {
			continue
		}
		overlapping = append(overlapping, processName(pid))
	}
	return hits, overlapping, nil
}

func setDPIAware() func() {
	if err := procSetThreadDpiAwarenessContext.Find(); err != nil {
		return func() {}
	}
	old, _, _ := procSetThreadDpiAwarenessContext.Call(dpiAwarenessContextPerMonitorAwareV2)
	return func() {
		if old != 0 {
			procSetThreadDpiAwarenessContext.Call(old)
		}
	}
}

func clientScreenRect(hwnd windows.HWND) (windows.Rect, bool) {
	var r windows.Rect
	if ret, _, _ := procGetClientRect.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&r))); ret == 0 {
		return r, false
	}
	pt := struct{ X, Y int32 }{}
	if ret, _, _ := procClientToScreen.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&pt))); ret == 0 {
		return r, false
	}
	r.Left += pt.X
	r.Right += pt.X
	r.Top += pt.Y
	r.Bottom += pt.Y
	return r, r.Right > r.Left && r.Bottom > r.Top
}

func intersects(a, b windows.Rect) bool {
	return a.Left < b.Right && b.Left < a.Right && a.Top < b.Bottom && b.Top < a.Bottom
}

func isIconic(hwnd windows.HWND) bool {
	ret, _, _ := procIsIconic.Call(uintptr(hwnd))
	return ret != 0
}

func isWindowVisible(hwnd uintptr) bool {
	h := windows.HWND(hwnd)
	return windows.IsWindow(h) && windows.IsWindowVisible(h)
}

// isCloaked 判断窗口是否被 DWM 隐藏（如后台 UWP 窗口、其他虚拟桌面上的窗口）。
func isCloaked(hwnd windows.HWND) bool {
	var cloaked uint32
	err := windows.DwmGetWindowAttribute(hwnd, windows.DWMWA_CLOAKED, unsafe.Pointer(&cloaked), uint32(unsafe.Sizeof(cloaked)))
	return err == nil && cloaked != 0
}

func processName(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return fmt.Sprintf("pid:%d", pid)
	}
	defer windows.CloseHandle(h)

	buf := make([]uint16, windows.MAX_LONG_PATH)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		return fmt.Sprintf("pid:%d", pid)
	}
	return filepath.Base(windows.UTF16ToString(buf[:size]))
}

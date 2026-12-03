//go:build windows

package windowocclusion

import (
	"fmt"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	gwHwndPrev = 3
	// GetWindow 循环遍历时窗口可能被销毁，限制次数防止死循环
	maxWindows = 1024
)

var (
	user32             = windows.NewLazySystemDLL("user32.dll")
	procGetWindow      = user32.NewProc("GetWindow")
	procIsIconic       = user32.NewProc("IsIconic")
	procGetClientRect  = user32.NewProc("GetClientRect")
	procClientToScreen = user32.NewProc("ClientToScreen")
	procGetWindowRect  = user32.NewProc("GetWindowRect")
)

// findOccluders 沿 Z 序从游戏窗口向上遍历，返回与游戏客户区重叠的可见窗口所属进程名。
func findOccluders(gameHwnd uintptr) ([]string, error) {
	game := windows.HWND(gameHwnd)
	gameRect, ok := clientScreenRect(game)
	if !ok {
		return nil, fmt.Errorf("failed to get game client rect")
	}
	var gamePid uint32
	if _, err := windows.GetWindowThreadProcessId(game, &gamePid); err != nil {
		return nil, fmt.Errorf("GetWindowThreadProcessId: %w", err)
	}

	var names []string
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
		names = append(names, processName(pid))
	}
	return names, nil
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

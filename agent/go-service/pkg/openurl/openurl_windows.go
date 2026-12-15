//go:build windows

package openurl

import "golang.org/x/sys/windows"

// open 直接调用 ShellExecuteW：不经过 cmd / rundll32，PATH 异常时也能打开，
// 链接里的 & 等字符也不会被命令行解析。
func open(url string) error {
	file, err := windows.UTF16PtrFromString(url)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, nil, file, nil, nil, windows.SW_SHOWNORMAL)
}

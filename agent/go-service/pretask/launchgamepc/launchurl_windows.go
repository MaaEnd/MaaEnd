//go:build windows

package launchgamepc

import (
	"fmt"
	"unsafe"

	"github.com/rs/zerolog/log"
	"golang.org/x/sys/windows"
)

const (
	logonWithProfile = 0x00000001
	sourceTokenAcc   = windows.TOKEN_DUPLICATE | windows.TOKEN_QUERY
)

var (
	advapi32                    = windows.NewLazySystemDLL("advapi32.dll")
	procCreateProcessWithTokenW = advapi32.NewProc("CreateProcessWithTokenW")
)

// shellPrimaryToken 复制当前桌面 shell（explorer.exe）的主令牌。
// shell 由用户登录会话创建，一直保持中完整性，用它的令牌创建的子进程不会继承调用方的提权身份
func shellPrimaryToken() (windows.Token, error) {
	shellWindow := windows.GetShellWindow()
	if shellWindow == 0 {
		return 0, fmt.Errorf("no shell window found")
	}

	var pid uint32
	if _, err := windows.GetWindowThreadProcessId(shellWindow, &pid); err != nil {
		return 0, fmt.Errorf("get shell process id failed: %w", err)
	}

	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 0, fmt.Errorf("open shell process failed: %w", err)
	}
	defer windows.CloseHandle(process)

	var sourceToken windows.Token
	if err := windows.OpenProcessToken(process, sourceTokenAcc, &sourceToken); err != nil {
		return 0, fmt.Errorf("open shell token failed: %w", err)
	}
	defer sourceToken.Close()

	var primaryToken windows.Token
	err = windows.DuplicateTokenEx(
		sourceToken,
		windows.TOKEN_ALL_ACCESS,
		nil,
		windows.SecurityImpersonation,
		windows.TokenPrimary,
		&primaryToken,
	)
	if err != nil {
		return 0, fmt.Errorf("duplicate shell token failed: %w", err)
	}
	return primaryToken, nil
}

// openLaunchURLForRegion 按区服打开启动链接，Epic 需要以 shell 的中完整性身份打开。
// 提权进程直接打开链接会让协议目标继承高完整性令牌，Epic 启动器冷启动时 WebView2 因此无法挂载（0x8007139F）
func openLaunchURLForRegion(region, url string) error {
	if region != regionEpic {
		return openLaunchURL(url)
	}
	// 取不到 shell 令牌时回退到直接打开，此时行为与改动前一致，不会因新增逻辑而无法启动
	if err := openLaunchURLAsUser(url); err != nil {
		log.Warn().
			Err(err).
			Str("component", component).
			Str("url", url).
			Msg("failed to open launch url as user, falling back to direct open")
		return openLaunchURL(url)
	}
	return nil
}

// openLaunchURLAsUser 以 shell 的中完整性身份打开链接，再交给系统协议处理程序
func openLaunchURLAsUser(url string) error {
	token, err := shellPrimaryToken()
	if err != nil {
		return err
	}
	defer token.Close()

	commandLine, err := windows.UTF16PtrFromString(`rundll32.exe url.dll,FileProtocolHandler "` + url + `"`)
	if err != nil {
		return err
	}

	startupInfo := windows.StartupInfo{Cb: uint32(unsafe.Sizeof(windows.StartupInfo{}))}
	var processInfo windows.ProcessInformation
	ret, _, callErr := procCreateProcessWithTokenW.Call(
		uintptr(token),
		logonWithProfile,
		0,
		uintptr(unsafe.Pointer(commandLine)),
		windows.CREATE_UNICODE_ENVIRONMENT,
		0,
		0,
		uintptr(unsafe.Pointer(&startupInfo)),
		uintptr(unsafe.Pointer(&processInfo)),
	)
	if ret == 0 {
		return fmt.Errorf("CreateProcessWithTokenW failed: %w", callErr)
	}
	windows.CloseHandle(processInfo.Process)
	windows.CloseHandle(processInfo.Thread)
	return nil
}

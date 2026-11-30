//go:build windows

package launchcloudweb

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
	"unsafe"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/fsutil"
	"github.com/rs/zerolog/log"
	"golang.org/x/sys/windows"
)

const (
	// 与 interface.json 中 CloudWeb 控制器的 class_regex 保持一致
	shellClassName     = "MaaEnd.CloudShell"
	shellWindowTimeout = 300 * time.Second
	pollInterval       = 1 * time.Second
	// 与 CloudShell ShellWindow::kMsgSetHideFloatingBall (WM_APP + 1) 保持一致
	wmAppSetHideFloatingBall = 0x8000 + 1
)

var (
	user32           = windows.NewLazySystemDLL("user32.dll")
	procFindWindowW  = user32.NewProc("FindWindowW")
	procPostMessageW = user32.NewProc("PostMessageW")
)

func run(hideFloatingBall bool) bool {
	if hwnd := findShellWindow(); hwnd != 0 {
		if err := syncHideFloatingBall(hwnd, hideFloatingBall); err != nil {
			log.Error().
				Err(err).
				Str("component", component).
				Bool("hide_floating_ball", hideFloatingBall).
				Msg("failed to sync hide floating ball to cloud shell")
			return false
		}
		log.Info().
			Str("component", component).
			Bool("hide_floating_ball", hideFloatingBall).
			Msg("cloud shell is already running")
		return true
	}

	exePath := fsutil.InstallPath("cloud-shell", "maaend-cloud.exe")
	if _, err := os.Stat(exePath); err != nil {
		log.Error().
			Err(err).
			Str("component", component).
			Str("path", exePath).
			Msg("cloud shell executable not found")
		return false
	}

	var shellArgs []string
	if hideFloatingBall {
		shellArgs = append(shellArgs, "--hide-floating-ball")
	}

	process, err := startDetached(exePath, shellArgs...)
	if err != nil {
		log.Error().
			Err(err).
			Str("component", component).
			Str("path", exePath).
			Msg("failed to start cloud shell")
		return false
	}
	log.Info().
		Str("component", component).
		Str("path", exePath).
		Bool("hide_floating_ball", hideFloatingBall).
		Int("pid", process.Pid).
		Msg("cloud shell started")

	// WebView2 Runtime 缺失等初始化失败会让外壳在窗口出现前退出，不必等到超时
	exited := make(chan *os.ProcessState, 1)
	go func() {
		state, _ := process.Wait()
		exited <- state
	}()

	deadline := time.After(shellWindowTimeout)
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		select {
		case state := <-exited:
			exitCode := -1
			if state != nil {
				exitCode = state.ExitCode()
			}
			log.Error().
				Str("component", component).
				Int("exit_code", exitCode).
				Msg("cloud shell exited before its window appeared, see debug/cloud-shell.log")
			return false
		case <-deadline:
			log.Error().
				Str("component", component).
				Dur("timeout", shellWindowTimeout).
				Msg("cloud shell window not found")
			return false
		case <-ticker.C:
			if findShellWindow() != 0 {
				log.Info().
					Str("component", component).
					Msg("cloud shell window is ready")
				return true
			}
		}
	}
}

// startDetached 启动外壳并让它活过 pretask：脱离控制台与进程组，不继承 MXU 读取 pretask 输出的管道。
// 工作目录设为安装目录，外壳的日志与登录数据落在 debug/、cache/ 下。
func startDetached(exePath string, args ...string) (*os.Process, error) {
	start := func(flags uint32) (*os.Process, error) {
		cmd := exec.Command(exePath, args...)
		cmd.Dir = fsutil.InstallPath()
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: flags}
		if err := cmd.Start(); err != nil {
			return nil, err
		}
		return cmd.Process, nil
	}

	flags := uint32(windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP)
	// 宿主若把 pretask 放进关闭即结束的作业对象，外壳会随 pretask 一起被结束，先尝试脱离作业
	process, err := start(flags | windows.CREATE_BREAKAWAY_FROM_JOB)
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		process, err = start(flags)
	}
	return process, err
}

func findShellWindow() uintptr {
	className, err := windows.UTF16PtrFromString(shellClassName)
	if err != nil {
		return 0
	}
	hwnd, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(className)), 0)
	return hwnd
}

func syncHideFloatingBall(hwnd uintptr, hide bool) error {
	var wparam uintptr
	if hide {
		wparam = 1
	}
	ret, _, err := procPostMessageW.Call(hwnd, wmAppSetHideFloatingBall, wparam, 0)
	if ret == 0 {
		if err != nil && !errors.Is(err, windows.ERROR_SUCCESS) {
			return err
		}
		return errors.New("PostMessageW failed")
	}
	return nil
}

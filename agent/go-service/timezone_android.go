//go:build android

package main

import (
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// initLocalTimezone 让 time.Local 跟随系统时区。
// Go 在 Android 上不读取系统时区，time.Local 固定为 UTC，会导致按本地时间切日的逻辑整体偏移。
func initLocalTimezone() (string, error) {
	out, err := exec.Command("/system/bin/getprop", "persist.sys.timezone").Output()
	if err != nil {
		return "", fmt.Errorf("getprop persist.sys.timezone: %w", err)
	}
	name := strings.TrimSpace(string(out))
	if name == "" {
		return "", fmt.Errorf("persist.sys.timezone is empty")
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return "", fmt.Errorf("load location %q: %w", name, err)
	}
	time.Local = loc
	return name, nil
}

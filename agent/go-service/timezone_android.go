//go:build android

package main

import (
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
)

// initLocalTimezone 让 time.Local 跟随系统时区。
// Go 在 Android 上不读取系统时区，time.Local 固定为 UTC，会导致按本地时间切日的逻辑整体偏移。
func initLocalTimezone() {
	name, loc, err := loadSystemTimezone()
	if err != nil {
		log.Warn().
			Err(err).
			Msg("Failed to resolve system timezone, falling back to UTC")
		return
	}
	time.Local = loc
	log.Info().
		Str("timezone", name).
		Msg("system timezone resolved")
}

func loadSystemTimezone() (string, *time.Location, error) {
	out, err := exec.Command("/system/bin/getprop", "persist.sys.timezone").Output()
	if err != nil {
		return "", nil, fmt.Errorf("getprop persist.sys.timezone: %w", err)
	}
	name := strings.TrimSpace(string(out))
	if name == "" {
		return "", nil, fmt.Errorf("persist.sys.timezone is empty")
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return "", nil, fmt.Errorf("load location %q: %w", name, err)
	}
	return name, loc, nil
}

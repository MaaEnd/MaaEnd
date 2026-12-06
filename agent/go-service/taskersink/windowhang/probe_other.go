//go:build !windows

package windowhang

import "time"

func probeWindow(_ uintptr) (time.Duration, bool, bool) {
	return 0, false, false
}

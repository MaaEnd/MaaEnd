// Package processutil 提供进程查询工具。
package processutil

import (
	"strings"

	"github.com/shirou/gopsutil/v4/process"
)

// IsRunning 按进程名查找进程（忽略大小写）。
func IsRunning(name string) (bool, error) {
	procs, err := process.Processes()
	if err != nil {
		return false, err
	}

	for _, p := range procs {
		procName, err := p.Name()
		if err == nil && strings.EqualFold(procName, name) {
			return true, nil
		}
	}
	return false, nil
}

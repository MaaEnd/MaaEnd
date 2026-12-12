//go:build windows

package closecloudshell

import (
	"strings"

	"github.com/rs/zerolog/log"
	"github.com/shirou/gopsutil/v4/process"
)

const shellProcessName = "maaend-cloud.exe"

func closeShell() bool {
	procs, err := process.Processes()
	if err != nil {
		log.Error().Err(err).Str("process", shellProcessName).Msg("CloseCloudShellAction failed to enumerate processes")
		return false
	}

	killedAny := false
	for _, p := range procs {
		name, err := p.Name()
		if err != nil || !strings.EqualFold(name, shellProcessName) {
			continue
		}

		killedAny = true
		if err := p.Kill(); err != nil {
			log.Error().Err(err).Str("process", shellProcessName).Msg("CloseCloudShellAction failed to kill process")
			return false
		}
	}

	if killedAny {
		log.Info().Str("process", shellProcessName).Msg("CloseCloudShellAction: process killed")
	} else {
		log.Info().Str("process", shellProcessName).Msg("CloseCloudShellAction: process not running")
	}
	return true
}

//go:build linux && !android

package closecloudshell

import (
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/cloudshell"
	"github.com/rs/zerolog/log"
)

func closeShell() bool {
	pid, running := cloudshell.RunningPID()
	if err := cloudshell.StopRunning(); err != nil {
		log.Error().Err(err).Msg("CloseCloudShellAction failed to stop cloud shell")
		return false
	}
	if running {
		log.Info().Int("pid", pid).Msg("CloseCloudShellAction: cloud shell stopped")
	} else {
		log.Info().Msg("CloseCloudShellAction: cloud shell not running")
	}
	return true
}

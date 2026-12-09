//go:build !windows && (!linux || android)

package closecloudshell

import "github.com/rs/zerolog/log"

func closeShell() bool {
	log.Info().Msg("CloseCloudShellAction: cloud web shell is not supported on this platform")
	return true
}

//go:build !windows && (!linux || android)

package launchcloudweb

import "github.com/rs/zerolog/log"

func run(hideFloatingBall bool) bool {
	log.Error().
		Str("component", component).
		Msg("cloud web shell is not supported on this platform")
	return false
}

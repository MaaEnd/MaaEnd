//go:build !windows

package launchcloudweb

import "github.com/rs/zerolog/log"

func run(hideFloatingBall bool) bool {
	_ = hideFloatingBall
	log.Error().
		Str("component", component).
		Msg("cloud web shell only supports Windows")
	return false
}

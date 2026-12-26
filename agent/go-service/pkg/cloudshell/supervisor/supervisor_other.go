//go:build !linux || android

package supervisor

import "github.com/rs/zerolog/log"

func Run([]string) int {
	log.Error().Msg("cloud shell is only supported on Linux")
	return 1
}

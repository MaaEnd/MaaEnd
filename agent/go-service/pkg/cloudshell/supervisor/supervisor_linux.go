//go:build linux && !android

package supervisor

import (
	"errors"
	"flag"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/cloudshell"
	"github.com/rs/zerolog/log"
)

// Run hosts the cloud shell for as long as gamescope keeps running. The
// pretask starts this process detached because the Wayland hint proxy must
// outlive the pretask itself.
func Run(args []string) int {
	flags := flag.NewFlagSet("cloudshell", flag.ContinueOnError)
	url := flags.String("url", cloudshell.DefaultURL, "page to open in the browser")
	hideFloatingBall := flags.Bool("hide-floating-ball", true, "hide in-game overlays")
	if err := flags.Parse(args); err != nil {
		return 2
	}

	session, err := cloudshell.Start(cloudshell.Options{
		URL:              *url,
		HideFloatingBall: *hideFloatingBall,
	})
	if errors.Is(err, cloudshell.ErrAlreadyRunning) {
		log.Info().Err(err).Msg("cloud shell is already running")
		return 0
	}
	if err != nil {
		log.Error().Err(err).Msg("failed to start cloud shell")
		return 1
	}

	var stopping atomic.Bool
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-signals
		stopping.Store(true)
		log.Info().Msg("stopping cloud shell")
		if err := session.Stop(); err != nil {
			log.Error().Err(err).Msg("failed to stop cloud shell")
		}
	}()

	if err := session.Wait(); err != nil && !stopping.Load() {
		log.Error().Err(err).Msg("cloud shell exited")
		return 1
	}
	return 0
}

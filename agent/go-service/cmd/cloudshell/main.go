//go:build linux && !android

package main

import (
	"flag"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/cloudshell"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

func main() {
	url := flag.String("url", "", "page to open in the gamescope browser")
	flag.Parse()

	log.Logger = log.Output(zerolog.ConsoleWriter{Out: os.Stderr})

	session, err := cloudshell.Start(*url)
	if err != nil {
		log.Error().Err(err).Msg("failed to start cloud shell")
		os.Exit(1)
	}

	log.Info().
		Str("profile", session.ProfileDir()).
		Int("pid", session.Pid()).
		Msg("cloud shell running, press Ctrl+C to stop")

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
		os.Exit(1)
	}
}

//go:build linux && !android

package launchcloudweb

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/cloudshell"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/fsutil"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/bytedance/sonic"
	"github.com/rs/zerolog/log"
)

const (
	shellReadyTimeout = 300 * time.Second
	shellPollInterval = 1 * time.Second
)

func run(hideFloatingBall bool) bool {
	if pid, ok := cloudshell.RunningPID(); ok {
		log.Info().
			Str("component", component).
			Int("pid", pid).
			Bool("hide_floating_ball", hideFloatingBall).
			Msg("cloud shell is already running")
		return true
	}

	if err := initMaa(); err != nil {
		log.Error().
			Err(err).
			Str("component", component).
			Msg("failed to initialize MaaFramework for gamescope discovery")
		return false
	}
	known := gamescopeDisplays()

	process, exited, err := startSupervisor(hideFloatingBall)
	if err != nil {
		log.Error().
			Err(err).
			Str("component", component).
			Msg("failed to start cloud shell supervisor")
		return false
	}
	log.Info().
		Str("component", component).
		Bool("hide_floating_ball", hideFloatingBall).
		Int("pid", process.Pid).
		Msg("cloud shell supervisor started")

	return waitShellReady(exited, known)
}

func initMaa() error {
	libDir := os.Getenv("MAAFW_BINARY_PATH")
	if libDir == "" {
		libDir = fsutil.InstallPath("maafw")
	}
	if err := maa.Init(
		maa.WithLibDir(libDir),
		maa.WithJSONEncoder(sonic.Marshal),
		maa.WithJSONDecoder(sonic.Unmarshal),
	); err != nil {
		return err
	}
	if err := maa.ConfigInitOption(fsutil.UserDataPath(), "{}"); err != nil {
		log.Warn().
			Err(err).
			Str("component", component).
			Msg("failed to init toolkit config option")
	}
	return nil
}

// startSupervisor launches the long-lived shell host. It gets its own session
// so it survives this pretask and does not share MXU's output pipes.
func startSupervisor(hideFloatingBall bool) (*os.Process, <-chan error, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, nil, fmt.Errorf("resolve executable: %w", err)
	}

	logPath := fsutil.UserDataPath("debug", "cloud-shell.log")
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return nil, nil, fmt.Errorf("create log dir: %w", err)
	}
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, nil, fmt.Errorf("open %s: %w", logPath, err)
	}
	defer logFile.Close()

	cmd := exec.Command(
		exe,
		"--cloudshell",
		"--url", cloudshell.DefaultURL,
		fmt.Sprintf("--hide-floating-ball=%t", hideFloatingBall),
	)
	cmd.Dir = fsutil.InstallPath()
	cmd.Env = os.Environ()
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return nil, nil, fmt.Errorf("start supervisor: %w", err)
	}

	exited := make(chan error, 1)
	go func() {
		exited <- cmd.Wait()
	}()
	return cmd.Process, exited, nil
}

// waitShellReady waits until MXU can discover the gamescope instance. The
// controller connection needs both the PipeWire node and the libei socket.
func waitShellReady(exited <-chan error, known map[uint32]struct{}) bool {
	deadline := time.After(shellReadyTimeout)
	ticker := time.NewTicker(shellPollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-exited:
			if pid, ok := cloudshell.RunningPID(); ok {
				log.Info().
					Str("component", component).
					Int("pid", pid).
					Msg("cloud shell is already running")
				return true
			}
			log.Error().
				Str("component", component).
				Msg("cloud shell supervisor exited before gamescope was ready")
			return false
		case <-deadline:
			log.Error().
				Str("component", component).
				Dur("timeout", shellReadyTimeout).
				Msg("gamescope instance did not become ready")
			return false
		case <-ticker.C:
			if instance, ok := findNewGamescope(known); ok {
				log.Info().
					Str("component", component).
					Uint32("display", instance.DisplayNo).
					Uint32("pipewire_node", instance.PipeWireNodeID).
					Str("eis_socket", instance.EisSocketPath).
					Msg("cloud shell gamescope instance is ready")
				return true
			}
		}
	}
}

func gamescopeDisplays() map[uint32]struct{} {
	known := make(map[uint32]struct{})
	instances, err := maa.FindGamescopeInstances()
	if err != nil {
		log.Warn().
			Err(err).
			Str("component", component).
			Msg("failed to enumerate existing gamescope instances")
		return known
	}
	for _, instance := range instances {
		known[instance.DisplayNo] = struct{}{}
	}
	return known
}

func findNewGamescope(known map[uint32]struct{}) (maa.GamescopeInstance, bool) {
	instances, err := maa.FindGamescopeInstances()
	if err != nil {
		log.Warn().
			Err(err).
			Str("component", component).
			Msg("failed to enumerate gamescope instances")
		return maa.GamescopeInstance{}, false
	}
	for _, instance := range instances {
		if _, ok := known[instance.DisplayNo]; ok {
			continue
		}
		if instance.PipeWireNodeID == 0 || instance.EisSocketPath == "" {
			continue
		}
		return *instance, true
	}
	return maa.GamescopeInstance{}, false
}

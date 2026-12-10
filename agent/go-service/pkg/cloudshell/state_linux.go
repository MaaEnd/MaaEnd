//go:build linux && !android

package cloudshell

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/fsutil"
)

const stateFileName = "shell.json"

// shellState locates the supervisor and the gamescope process it owns. The
// start times guard against PID reuse after a crash.
type shellState struct {
	SupervisorPID   int    `json:"supervisor_pid"`
	SupervisorStart string `json:"supervisor_start"`
	GamescopePID    int    `json:"gamescope_pid"`
	GamescopeStart  string `json:"gamescope_start"`
	BidiPort        int    `json:"bidi_port"`
}

func statePath() string {
	return fsutil.UserDataPath("cache", "cloud-shell", stateFileName)
}

func writeState(gamescopePID, bidiPort int) error {
	supervisorStart, ok := processInfo(os.Getpid())
	if !ok {
		return errors.New("read supervisor start time")
	}
	gamescopeStart, ok := processInfo(gamescopePID)
	if !ok {
		return errors.New("read gamescope start time")
	}
	data, err := json.Marshal(shellState{
		SupervisorPID:   os.Getpid(),
		SupervisorStart: supervisorStart,
		GamescopePID:    gamescopePID,
		GamescopeStart:  gamescopeStart,
		BidiPort:        bidiPort,
	})
	if err != nil {
		return err
	}
	path := statePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

func readState() (shellState, error) {
	var state shellState
	data, err := os.ReadFile(statePath())
	if err != nil {
		return state, err
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return state, err
	}
	return state, nil
}

func clearState() {
	_ = os.Remove(statePath())
}

// processInfo returns the start time of pid from /proc/<pid>/stat Field 22,
// reporting false for missing or zombie processes.
func processInfo(pid int) (string, bool) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return "", false
	}
	// The comm field is parenthesized and may contain spaces.
	raw := string(data)
	end := strings.LastIndexByte(raw, ')')
	if end < 0 {
		return "", false
	}
	fields := strings.Fields(raw[end+1:])
	// Field 3 (state) is the first one after the comm.
	if len(fields) < 20 || fields[0] == "Z" {
		return "", false
	}
	return fields[19], true
}

func processAlive(pid int, start string) bool {
	if pid <= 0 {
		return false
	}
	current, ok := processInfo(pid)
	return ok && current == start
}

// RunningPID returns the supervisor PID of a live shell, if one is recorded.
func RunningPID() (int, bool) {
	state, err := readState()
	if err != nil || !processAlive(state.SupervisorPID, state.SupervisorStart) {
		return 0, false
	}
	return state.SupervisorPID, true
}

// StopRunning terminates the shell started by Start, including the gamescope
// process group, and clears the recorded state.
func StopRunning() error {
	state, err := readState()
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	defer clearState()

	if processAlive(state.SupervisorPID, state.SupervisorStart) {
		_ = syscall.Kill(state.SupervisorPID, syscall.SIGTERM)
		if !waitProcessExit(state.SupervisorPID, state.SupervisorStart, 5*time.Second) {
			_ = syscall.Kill(state.SupervisorPID, syscall.SIGKILL)
		}
	}
	if processAlive(state.GamescopePID, state.GamescopeStart) {
		_ = syscall.Kill(-state.GamescopePID, syscall.SIGTERM)
		if !waitProcessExit(state.GamescopePID, state.GamescopeStart, 5*time.Second) {
			_ = syscall.Kill(-state.GamescopePID, syscall.SIGKILL)
		}
	}
	return nil
}

func waitProcessExit(pid int, start string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !processAlive(pid, start) {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return !processAlive(pid, start)
}

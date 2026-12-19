//go:build linux && !android

package cloudshell

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/pienv"
	"github.com/rs/zerolog/log"
)

const (
	inputSocketName      = "maaend-cloud-web.sock"
	controllerMarkerName = "maaend-cloud-web.controller"
)

func runtimePath(name string) string {
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		return filepath.Join(dir, name)
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("%s-%d", name, os.Getuid()))
}

func inputSocketPath() string {
	return runtimePath(inputSocketName)
}

// MarkSelectedController lets the controller-event plugin know whether the
// current PI controller is the one whose relative moves belong to this shell.
func MarkSelectedController() {
	path := runtimePath(controllerMarkerName)
	if pienv.ControllerName() != "CloudWeb-Linux" {
		_ = os.Remove(path)
		return
	}
	if err := os.WriteFile(path, []byte("1"), 0o600); err != nil {
		log.Warn().Err(err).Str("path", path).Msg("cloud shell: write controller marker failed")
	}
}

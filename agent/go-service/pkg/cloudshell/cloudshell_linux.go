//go:build linux && !android

package cloudshell

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/fsutil"
	"github.com/rs/zerolog/log"
)

const (
	component   = "cloudshell"
	shellWidth  = 1280
	shellHeight = 720
)

// userJS is replayed by Firefox on every start, so the automation-friendly
// defaults below win over anything stored in prefs.js.
var userJS = []byte(`user_pref("browser.aboutwelcome.enabled", false);
user_pref("browser.shell.checkDefaultBrowser", false);
user_pref("browser.startup.homepage_override.mstone", "ignore");
user_pref("browser.startup.page", 0);
user_pref("browser.newtabpage.enabled", false);
user_pref("browser.sessionstore.resume_from_crash", false);
user_pref("browser.sessionstore.warnOnQuit", false);
user_pref("browser.tabs.warnOnClose", false);
user_pref("browser.warnOnQuit", false);
user_pref("datareporting.healthreport.uploadEnabled", false);
user_pref("datareporting.policy.dataSubmissionEnabled", false);
user_pref("toolkit.telemetry.enabled", false);
user_pref("toolkit.telemetry.reportingpolicy.firstRun", false);
user_pref("toolkit.startup.max_resumed_crashes", -1);
user_pref("app.update.enabled", false);
user_pref("app.update.auto", false);
user_pref("extensions.update.enabled", false);
user_pref("signon.rememberSignons", false);
user_pref("network.captive-portal-service.enabled", false);
`)

// Session owns a running gamescope instance with Firefox nested inside it.
type Session struct {
	cmd        *exec.Cmd
	profileDir string
	proxy      *waylandHintProxy
	closeOnce  sync.Once
}

// Start prepares a dedicated Firefox profile under PI_USER_DATA_DIR and starts
// gamescope with a 1280x720 nested viewport. When url is non-empty, Firefox
// opens it in kiosk mode.
//
// On Wayland sessions gamescope is routed through a small proxy that marks its
// toplevel as fixed size, so tiling compositors that honor that hint open the
// window floating instead of resizing it.
//
// The caller must either call Stop and then Wait, or call Wait to block until
// the gamescope window is closed.
func Start(url string) (*Session, error) {
	gamescope, err := exec.LookPath("gamescope")
	if err != nil {
		return nil, fmt.Errorf("locate gamescope: %w", err)
	}
	firefox, err := exec.LookPath("firefox")
	if err != nil {
		return nil, fmt.Errorf("locate firefox: %w", err)
	}

	userDataDir, err := fsutil.UserDataDir()
	if err != nil {
		return nil, fmt.Errorf("resolve user data dir: %w", err)
	}
	profileDir := filepath.Join(userDataDir, "cache", "cloud-shell", "firefox")
	if err := prepareProfile(profileDir); err != nil {
		return nil, err
	}

	proxy, err := newWaylandHintProxy(shellWidth, shellHeight)
	if err != nil {
		log.Warn().
			Err(err).
			Str("component", component).
			Msg("cloud shell: Wayland hint proxy unavailable, the window may be tiled")
	} else {
		log.Debug().
			Str("component", component).
			Str("wayland_proxy", proxy.SocketPath()).
			Msg("cloud shell: fixed-size hint proxy active")
	}

	args := []string{
		"-W", strconv.Itoa(shellWidth),
		"-H", strconv.Itoa(shellHeight),
		"-w", strconv.Itoa(shellWidth),
		"-h", strconv.Itoa(shellHeight),
		"-b", "--",
		firefox, "--kiosk", "--new-instance", "--profile", profileDir,
	}
	if url != "" {
		args = append(args, url)
	}

	cmd := exec.Command(gamescope, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = os.Environ()
	if proxy != nil {
		cmd.Env = setEnv(cmd.Env, "WAYLAND_DISPLAY", proxy.SocketPath())
		cmd.Env = unsetEnv(cmd.Env, "WAYLAND_SOCKET")
	}
	if err := cmd.Start(); err != nil {
		if proxy != nil {
			proxy.Close()
		}
		return nil, fmt.Errorf("start gamescope: %w", err)
	}

	log.Info().
		Str("component", component).
		Str("profile", profileDir).
		Int("pid", cmd.Process.Pid).
		Msg("cloud shell started")

	return &Session{cmd: cmd, profileDir: profileDir, proxy: proxy}, nil
}

// prepareProfile creates the profile directory and seeds user.js before the
// first Firefox start.
func prepareProfile(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create profile dir %s: %w", dir, err)
	}
	path := filepath.Join(dir, "user.js")
	if err := os.WriteFile(path, userJS, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// ProfileDir returns the Firefox profile directory used by the session.
func (s *Session) ProfileDir() string {
	return s.profileDir
}

// Pid returns the gamescope process ID.
func (s *Session) Pid() int {
	if s == nil || s.cmd == nil || s.cmd.Process == nil {
		return 0
	}
	return s.cmd.Process.Pid
}

// Wait blocks until gamescope exits and returns its exit status.
func (s *Session) Wait() error {
	err := s.cmd.Wait()
	s.closeProxy()
	return err
}

func (s *Session) closeProxy() {
	s.closeOnce.Do(func() {
		if s.proxy != nil {
			s.proxy.Close()
		}
	})
}

// Stop terminates the gamescope process group, which also closes Firefox.
func (s *Session) Stop() error {
	if s == nil || s.cmd == nil || s.cmd.Process == nil {
		return nil
	}
	s.closeProxy()
	err := syscall.Kill(-s.cmd.Process.Pid, syscall.SIGTERM)
	if errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return err
}

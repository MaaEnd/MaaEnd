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
// Loads chrome/userContent.css, which hides the in-game overlays.
user_pref("toolkit.legacyUserProfileCustomizations.stylesheets", true);
// WebGL2 upscaling changes pixels per GPU and replaces the raw video.
user_pref("webgl.enable-webgl2", false);
// Automation clicks by absolute coordinate; pointer lock would break them.
user_pref("dom.pointer-lock.enabled", false);
`)

// pageCSS mirrors the overlay hiding in CloudShell/scripts/cloud_policy.js. A
// profile cannot inject a content script into Firefox release builds, so the
// floating menu button and network latency badge are hidden unconditionally.
var pageCSS = []byte(`@-moz-document domain("hypergryph.com") {
  div:has(> button[aria-label="游戏菜单"]),
  #game-video ~ div:has(svg):not(:has(input, textarea, button)) {
    visibility: hidden !important;
    pointer-events: none !important;
  }
}
`)

// DefaultURL is the cloud game page opened when Options.URL is empty.
const DefaultURL = "https://endfield.hypergryph.com/cloud"

// ErrAlreadyRunning reports that a shell recorded in the user data directory is
// still alive.
var ErrAlreadyRunning = errors.New("cloud shell is already running")

// Options controls the shell started by Start.
type Options struct {
	URL              string
	HideFloatingBall bool
}

// Session owns a running gamescope instance with Firefox nested inside it.
type Session struct {
	cmd        *exec.Cmd
	profileDir string
	proxy      *waylandHintProxy
	bridge     *shellBridge
	bidiPort   int
	closeOnce  sync.Once
}

// Start prepares a dedicated Firefox profile under PI_USER_DATA_DIR and starts
// gamescope with a 1280x720 nested viewport. Firefox opens Options.URL in kiosk
// mode.
//
// On Wayland sessions gamescope is routed through a small proxy that marks its
// toplevel as fixed size, so tiling compositors that honor that hint open the
// window floating instead of resizing it.
//
// The caller must either call Stop and then Wait, or call Wait to block until
// the gamescope window is closed.
func Start(opts Options) (*Session, error) {
	if pid, ok := RunningPID(); ok {
		return nil, fmt.Errorf("%w (pid %d)", ErrAlreadyRunning, pid)
	}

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
	if err := prepareProfile(profileDir, opts.HideFloatingBall); err != nil {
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

	bidiPort, err := freePort()
	if err != nil {
		return nil, fmt.Errorf("reserve bidi port: %w", err)
	}

	args := []string{
		"-W", strconv.Itoa(shellWidth),
		"-H", strconv.Itoa(shellHeight),
		"-w", strconv.Itoa(shellWidth),
		"-h", strconv.Itoa(shellHeight),
		"-b", "--",
		firefox, "--kiosk", "--new-instance", "--profile", profileDir,
		fmt.Sprintf("--remote-debugging-port=%d", bidiPort),
	}
	if opts.URL != "" {
		args = append(args, opts.URL)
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
	if err := writeState(cmd.Process.Pid, bidiPort); err != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		if proxy != nil {
			proxy.Close()
		}
		return nil, fmt.Errorf("record shell state: %w", err)
	}

	log.Info().
		Str("component", component).
		Str("profile", profileDir).
		Int("pid", cmd.Process.Pid).
		Int("bidi_port", bidiPort).
		Msg("cloud shell started")

	bridge := newShellBridge(bidiPort)
	bridge.start()

	return &Session{cmd: cmd, profileDir: profileDir, proxy: proxy, bridge: bridge, bidiPort: bidiPort}, nil
}

// prepareProfile creates the profile directory and seeds user.js and the
// optional user content stylesheet before the first Firefox start.
func prepareProfile(dir string, hideFloatingBall bool) error {
	chromeDir := filepath.Join(dir, "chrome")
	if err := os.MkdirAll(chromeDir, 0o700); err != nil {
		return fmt.Errorf("create profile dir %s: %w", chromeDir, err)
	}
	userJSPath := filepath.Join(dir, "user.js")
	if err := os.WriteFile(userJSPath, userJS, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", userJSPath, err)
	}
	cssPath := filepath.Join(chromeDir, "userContent.css")
	if !hideFloatingBall {
		if err := os.Remove(cssPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove %s: %w", cssPath, err)
		}
		return nil
	}
	if err := os.WriteFile(cssPath, pageCSS, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", cssPath, err)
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
	clearState()
	return err
}

func (s *Session) closeProxy() {
	s.closeOnce.Do(func() {
		if s.bridge != nil {
			s.bridge.stop()
		}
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
	clearState()
	err := syscall.Kill(-s.cmd.Process.Pid, syscall.SIGTERM)
	if errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return err
}

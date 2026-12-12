package intelarchive

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/i18n"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/maafocus"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
	"github.com/rs/zerolog/log"
)

var _ maa.CustomActionRunner = &ShowInventoryAction{}
var _ maa.CustomActionRunner = &ResetSessionAction{}

// windowsFallbackSystem32 is used when %SystemRoot% is missing from the inherited
// environment, so the absolute launcher path still resolves.
const windowsFallbackSystem32 = `C:\Windows\System32`

// ShowInventoryAction opens an Open Endfieldmap OEA import URL for the unlocked archive list.
type ShowInventoryAction struct{}

// ResetSessionAction clears the in-memory unlock session before a fresh scan.
type ResetSessionAction struct{}

func (a *ResetSessionAction) Run(_ *maa.Context, _ *maa.CustomActionArg) bool {
	resetSession()
	log.Info().Str("component", component).Msg("intel archive session reset")
	return true
}

func (a *ShowInventoryAction) Run(ctx *maa.Context, _ *maa.CustomActionArg) bool {
	collected := sessionUnlockedIDs()
	if len(collected) == 0 {
		log.Warn().Str("component", component).Msg("session unlocked list is empty")
	}

	idx, err := loadCatalogIndex()
	if err != nil {
		log.Error().Err(err).Str("component", component).Msg("failed to load catalog for import")
		return false
	}

	url, err := buildIntelImportURL(collected, idx.AllUnlockIDs)
	if err != nil {
		log.Error().Err(err).Str("component", component).Msg("failed to build intel import url")
		return false
	}

	log.Info().
		Str("component", component).
		Int("collected", len(collected)).
		Int("catalog", len(idx.AllUnlockIDs)).
		Int("url_len", len(url)).
		Str("url", url).
		Msg("intel import url built")

	if openBrowser(url) {
		maafocus.Print(ctx, i18n.T("intelarchive.report_opened"))
	} else {
		// The import URL itself is valid, so the task still succeeds; hand the link to the
		// user instead of leaving them with an empty report.
		log.Error().
			Str("component", component).
			Str("url", url).
			Msg("failed to open browser, import url reported to user")
		maafocus.Print(ctx, i18n.T("intelarchive.report_open_failed", url))
	}
	return true
}

func buildIntelImportURL(collected, allUnlockIDs []string) (string, error) {
	collected = dedupeStrings(collected)
	owned := make(map[string]struct{}, len(collected))
	for _, id := range collected {
		owned[id] = struct{}{}
	}
	notCollected := make([]string, 0, len(allUnlockIDs))
	for _, id := range allUnlockIDs {
		if id == "" {
			continue
		}
		if _, ok := owned[id]; !ok {
			notCollected = append(notCollected, id)
		}
	}

	jsonBytes, err := json.Marshal(map[string]any{
		"majorVersion": 0,
		"minorVersion": 0,
		"data": map[string]any{
			"oeaVersion": "maaend",
			"prtsAllItems": map[string]any{
				"collected":    collected,
				"notCollected": notCollected,
			},
		},
	})
	if err != nil {
		return "", fmt.Errorf("marshal import payload: %w", err)
	}

	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(jsonBytes); err != nil {
		_ = zw.Close()
		return "", fmt.Errorf("gzip import payload: %w", err)
	}
	if err := zw.Close(); err != nil {
		return "", fmt.Errorf("close gzip writer: %w", err)
	}

	return "https://oem.re/i/MAE-0-" + base64.RawURLEncoding.EncodeToString(buf.Bytes()), nil
}

// browserCandidate is one launcher command that may open a URL in the user's browser.
type browserCandidate struct {
	// name is the short launcher label used in logs, e.g. "cmd.exe".
	name string
	// path is an absolute executable path, or a bare command name for a PATH lookup.
	path string
	args []string
}

// browserCandidates lists the launcher commands to try in order for the given platform.
// systemRoot is %SystemRoot% and is only used on Windows.
func browserCandidates(goos, systemRoot, target string) []browserCandidate {
	switch goos {
	case "windows":
		return windowsBrowserCandidates(systemRoot, target)
	case "darwin":
		return []browserCandidate{{name: "open", path: "open", args: []string{target}}}
	default:
		return []browserCandidate{{name: "xdg-open", path: "xdg-open", args: []string{target}}}
	}
}

// windowsBrowserCandidates prefers absolute launcher paths so the browser still opens when
// the inherited PATH has no System32 (issue #7866). PATH lookups are the last resort.
func windowsBrowserCandidates(systemRoot, target string) []browserCandidate {
	dirs := make([]string, 0, 2)
	if root := strings.TrimSpace(systemRoot); root != "" {
		dirs = append(dirs, strings.TrimRight(root, `\/`)+`\System32`)
	}
	dirs = append(dirs, windowsFallbackSystem32)

	candidates := make([]browserCandidate, 0, len(dirs)*2+2)
	for _, dir := range dirs {
		candidates = append(candidates, browserCandidate{
			name: "cmd.exe",
			path: dir + `\cmd.exe`,
			args: []string{"/c", "start", "", target},
		})
	}
	for _, dir := range dirs {
		candidates = append(candidates, browserCandidate{
			name: "rundll32.exe",
			path: dir + `\rundll32.exe`,
			args: []string{"url.dll,FileProtocolHandler", target},
		})
	}
	candidates = append(candidates,
		browserCandidate{
			name: "rundll32",
			path: "rundll32",
			args: []string{"url.dll,FileProtocolHandler", target},
		},
		browserCandidate{
			name: "cmd",
			path: "cmd",
			args: []string{"/c", "start", "", target},
		},
	)
	return dedupeBrowserCandidates(candidates)
}

// dedupeBrowserCandidates drops repeated executables (e.g. when %SystemRoot% is C:\Windows),
// keeping the first — that is, the preferred — occurrence.
func dedupeBrowserCandidates(candidates []browserCandidate) []browserCandidate {
	seen := make(map[string]struct{}, len(candidates))
	out := make([]browserCandidate, 0, len(candidates))
	for _, cand := range candidates {
		key := strings.ToLower(cand.path)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, cand)
	}
	return out
}

// startBrowserCommand starts the launcher and reaps it asynchronously to avoid zombies.
var startBrowserCommand = func(cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait() //nolint:errcheck
	return nil
}

func openBrowser(target string) bool {
	return openBrowserWith(runtime.GOOS, os.Getenv("SystemRoot"), target, startBrowserCommand)
}

// openBrowserWith tries every launcher candidate until one starts successfully.
func openBrowserWith(goos, systemRoot, target string, start func(*exec.Cmd) error) bool {
	for _, cand := range browserCandidates(goos, systemRoot, target) {
		if err := start(exec.Command(cand.path, cand.args...)); err != nil {
			log.Warn().
				Err(err).
				Str("component", component).
				Str("launcher", cand.name).
				Str("executable", cand.path).
				Msg("failed to launch browser, trying next launcher")
			continue
		}
		log.Info().
			Str("component", component).
			Str("launcher", cand.name).
			Str("executable", cand.path).
			Msg("browser launcher started")
		return true
	}
	return false
}

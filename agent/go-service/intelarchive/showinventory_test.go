package intelarchive

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func candidatePaths(candidates []browserCandidate) []string {
	paths := make([]string, 0, len(candidates))
	for _, cand := range candidates {
		paths = append(paths, cand.path)
	}
	return paths
}

func indexOfCandidate(candidates []browserCandidate, path string) int {
	for i, cand := range candidates {
		if strings.EqualFold(cand.path, path) {
			return i
		}
	}
	return -1
}

func TestBrowserCandidatesWindowsPrefersAbsoluteLaunchers(t *testing.T) {
	candidates := browserCandidates("windows", `C:\Windows`, "https://oem.re/i/MAE-0-demo")

	if len(candidates) == 0 {
		t.Fatal("browserCandidates(windows) returned no candidates")
	}
	if got, want := candidates[0].path, `C:\Windows\System32\cmd.exe`; got != want {
		t.Fatalf("first candidate path = %q, want absolute cmd.exe %q", got, want)
	}
	if got, want := candidates[0].args, []string{"/c", "start", "", "https://oem.re/i/MAE-0-demo"}; !slices.Equal(got, want) {
		t.Fatalf("first candidate args = %v, want %v", got, want)
	}

	cmdIdx := indexOfCandidate(candidates, `C:\Windows\System32\cmd.exe`)
	rundll32Idx := indexOfCandidate(candidates, `C:\Windows\System32\rundll32.exe`)
	if rundll32Idx < 0 {
		t.Fatalf("absolute rundll32.exe candidate missing, got %v", candidatePaths(candidates))
	}
	if rundll32Idx < cmdIdx {
		t.Fatalf("rundll32 candidate at %d should come after absolute cmd at %d", rundll32Idx, cmdIdx)
	}
	if got := candidates[rundll32Idx].args; !slices.Equal(got, []string{"url.dll,FileProtocolHandler", "https://oem.re/i/MAE-0-demo"}) {
		t.Fatalf("rundll32 args = %v", got)
	}

	// PATH resolution is only allowed as the very last resort.
	last := candidates[len(candidates)-1]
	if last.path != "cmd" {
		t.Fatalf("last candidate path = %q, want PATH-resolved %q", last.path, "cmd")
	}
}

func TestBrowserCandidatesWindowsFallsBackWithoutSystemRoot(t *testing.T) {
	candidates := browserCandidates("windows", "", "https://oem.re/i/MAE-0-demo")

	if got, want := candidates[0].path, `C:\Windows\System32\cmd.exe`; got != want {
		t.Fatalf("first candidate path = %q, want fallback %q", got, want)
	}
	if idx := indexOfCandidate(candidates, `C:\Windows\System32\rundll32.exe`); idx < 0 {
		t.Fatalf("fallback rundll32.exe candidate missing, got %v", candidatePaths(candidates))
	}
	if idx := indexOfCandidate(candidates, "rundll32"); idx < 0 {
		t.Fatalf("PATH rundll32 candidate missing, got %v", candidatePaths(candidates))
	}
}

func TestBrowserCandidatesWindowsHonoursCustomSystemRoot(t *testing.T) {
	candidates := browserCandidates("windows", `D:\WinOs\`, "https://oem.re/i/MAE-0-demo")

	if got, want := candidates[0].path, `D:\WinOs\System32\cmd.exe`; got != want {
		t.Fatalf("first candidate path = %q, want %q", got, want)
	}
	for _, want := range []string{`C:\Windows\System32\cmd.exe`, `C:\Windows\System32\rundll32.exe`} {
		if idx := indexOfCandidate(candidates, want); idx < 0 {
			t.Fatalf("fallback candidate %q missing, got %v", want, candidatePaths(candidates))
		}
	}
}

func TestBrowserCandidatesWindowsDedupesAbsolutePaths(t *testing.T) {
	candidates := browserCandidates("windows", `C:\Windows`, "https://oem.re/i/MAE-0-demo")

	seen := make(map[string]struct{}, len(candidates))
	for _, cand := range candidates {
		key := strings.ToLower(cand.path)
		if _, ok := seen[key]; ok {
			t.Fatalf("duplicate candidate path %q in %v", cand.path, candidatePaths(candidates))
		}
		seen[key] = struct{}{}
	}

	// %SystemRoot% is C:\Windows, so the explicit and fallback absolute paths collapse into
	// one cmd.exe and one rundll32.exe candidate: 2 absolute + 2 PATH lookups.
	if got, want := len(candidates), 4; got != want {
		t.Fatalf("candidate count = %d, want %d (%v)", got, want, candidatePaths(candidates))
	}
}

func TestBrowserCandidatesOtherPlatforms(t *testing.T) {
	tests := []struct {
		goos     string
		wantPath string
	}{
		{goos: "darwin", wantPath: "open"},
		{goos: "linux", wantPath: "xdg-open"},
	}
	for _, tc := range tests {
		candidates := browserCandidates(tc.goos, `C:\Windows`, "https://oem.re/i/MAE-0-demo")
		if len(candidates) != 1 {
			t.Fatalf("%s candidate count = %d, want 1 (%v)", tc.goos, len(candidates), candidatePaths(candidates))
		}
		if got := candidates[0].path; got != tc.wantPath {
			t.Fatalf("%s candidate path = %q, want %q", tc.goos, got, tc.wantPath)
		}
		if got, want := candidates[0].args, []string{"https://oem.re/i/MAE-0-demo"}; !slices.Equal(got, want) {
			t.Fatalf("%s candidate args = %v, want %v", tc.goos, got, want)
		}
	}
}

func TestOpenBrowserWithFailsWhenEveryCandidateFails(t *testing.T) {
	launched := make([]string, 0, 6)
	start := func(cmd *exec.Cmd) error {
		// Args[0] keeps the candidate path as built; Cmd.Path may already be PATH-resolved.
		launched = append(launched, cmd.Args[0])
		return errors.New("executable file not found in %PATH%")
	}

	if openBrowserWith("windows", `C:\Windows`, "https://oem.re/i/MAE-0-demo", start) {
		t.Fatal("openBrowserWith returned true although every candidate failed")
	}

	want := candidatePaths(browserCandidates("windows", `C:\Windows`, "https://oem.re/i/MAE-0-demo"))
	if !slices.Equal(launched, want) {
		t.Fatalf("launched %v, want every candidate %v", launched, want)
	}
}

func TestOpenBrowserWithStopsAtFirstSuccess(t *testing.T) {
	attempts := 0
	start := func(*exec.Cmd) error {
		attempts++
		return nil
	}

	if !openBrowserWith("windows", `C:\Windows`, "https://oem.re/i/MAE-0-demo", start) {
		t.Fatal("openBrowserWith returned false although the first candidate started")
	}
	if attempts != 1 {
		t.Fatalf("attempts = %d, want 1 (stop after first success)", attempts)
	}
}

func TestOpenBrowserWithFallsThroughToLaterCandidate(t *testing.T) {
	attempts := 0
	start := func(*exec.Cmd) error {
		attempts++
		if attempts == 1 {
			return errors.New("executable file not found in %PATH%")
		}
		return nil
	}

	if !openBrowserWith("windows", "", "https://oem.re/i/MAE-0-demo", start) {
		t.Fatal("openBrowserWith returned false although a later candidate started")
	}
	if attempts != 2 {
		t.Fatalf("attempts = %d, want 2", attempts)
	}
}

func TestOpenBrowserWithNonexistentExecutable(t *testing.T) {
	// Real exec.Command plus a path that cannot exist: the failure path is exercised without
	// opening a browser window.
	if openBrowserWith("linux", "", "https://oem.re/i/MAE-0-demo", startBrowserCommandForTest("xdg-open-expected-missing")) {
		t.Fatal("openBrowserWith returned true for a nonexistent executable")
	}
}

// startBrowserCommandForTest mirrors startBrowserCommand but forces the executable path,
// so the test never resolves a real browser launcher.
func startBrowserCommandForTest(path string) func(*exec.Cmd) error {
	return func(cmd *exec.Cmd) error {
		cmd.Path = path
		cmd.Args = []string{path}
		return startBrowserCommand(cmd)
	}
}

type intelImportPayload struct {
	MajorVersion int `json:"majorVersion"`
	MinorVersion int `json:"minorVersion"`
	Data         struct {
		OeaVersion   string `json:"oeaVersion"`
		PrtsAllItems struct {
			Collected    []string `json:"collected"`
			NotCollected []string `json:"notCollected"`
		} `json:"prtsAllItems"`
	} `json:"data"`
}

func decodeIntelImportURL(t *testing.T, url string) intelImportPayload {
	t.Helper()

	encoded, ok := strings.CutPrefix(url, "https://oem.re/i/MAE-0-")
	if !ok {
		t.Fatalf("url %q does not start with the Open Endfieldmap prefix", url)
	}

	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("base64url decode: %v", err)
	}

	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	defer zr.Close() //nolint:errcheck

	var payload intelImportPayload
	if err := json.NewDecoder(zr).Decode(&payload); err != nil {
		t.Fatalf("json decode: %v", err)
	}
	return payload
}

func TestBuildIntelImportURL(t *testing.T) {
	collected := []string{"ID-2", "ID-1", "ID-2", "  ", " ID-1 "}
	allUnlockIDs := []string{"ID-1", "ID-2", "ID-3", "", "ID-4"}

	url, err := buildIntelImportURL(collected, allUnlockIDs)
	if err != nil {
		t.Fatalf("buildIntelImportURL returned error: %v", err)
	}

	payload := decodeIntelImportURL(t, url)

	if payload.MajorVersion != 0 || payload.MinorVersion != 0 {
		t.Fatalf("version = %d.%d, want 0.0", payload.MajorVersion, payload.MinorVersion)
	}
	if payload.Data.OeaVersion != "maaend" {
		t.Fatalf("oeaVersion = %q, want %q", payload.Data.OeaVersion, "maaend")
	}
	if got, want := payload.Data.PrtsAllItems.Collected, []string{"ID-2", "ID-1"}; !slices.Equal(got, want) {
		t.Fatalf("collected = %v, want %v (deduped, blanks dropped, order kept)", got, want)
	}
	if got, want := payload.Data.PrtsAllItems.NotCollected, []string{"ID-3", "ID-4"}; !slices.Equal(got, want) {
		t.Fatalf("notCollected = %v, want %v (catalog minus collected, blanks dropped)", got, want)
	}
}

func TestBuildIntelImportURLWithEmptyInputs(t *testing.T) {
	url, err := buildIntelImportURL(nil, []string{})
	if err != nil {
		t.Fatalf("buildIntelImportURL returned error: %v", err)
	}

	payload := decodeIntelImportURL(t, url)
	if got, want := len(payload.Data.PrtsAllItems.Collected), 0; got != want {
		t.Fatalf("collected length = %d, want %d", got, want)
	}
	if got, want := len(payload.Data.PrtsAllItems.NotCollected), 0; got != want {
		t.Fatalf("notCollected length = %d, want %d", got, want)
	}
}

// Package installps1_test runs install.ps1 against a release served from the test, on the PowerShell this machine has.
package installps1_test

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/release"
	"github.com/agentic-software-engineers/o3s/test/stacktest"
)

// script is the installer under test.
const script = "../../install.ps1"

// repo is the checkout the installer and the programs it installs come from.
const repo = "../.."

// powerShell finds the PowerShell that runs the installer, Windows' own where the machine has it, and stops the test
// where the machine has none.
func powerShell(t *testing.T) string {
	t.Helper()
	// Take the first PowerShell this machine has
	for _, name := range []string{"powershell", "pwsh"} {
		// Hand back a PowerShell on PATH
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	t.Skip("install.ps1 runs on PowerShell, which this machine lacks")
	return ""
}

// onWindows stops the test off Windows, where the installed binary runs and the machine names its own architecture.
func onWindows(t *testing.T) {
	t.Helper()
	// Leave the check to a Windows machine
	if runtime.GOOS != "windows" {
		t.Skip("install.ps1 runs the binary it installs on Windows")
	}
}

// aRelease serves a release's files with checksums that match them until tampered with.
func aRelease(t *testing.T, files map[string][]byte, tampered bool) string {
	t.Helper()
	s := httptest.NewServer(http.FileServer(http.Dir(releaseFiles(t, files, tampered))))
	t.Cleanup(s.Close)
	return s.URL
}

// requests counts the requests a release's server took, by the path asked for.
type requests struct {
	mu    sync.Mutex
	paths map[string]int
}

// of is how many requests asked for the path.
func (r *requests) of(path string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.paths[path]
}

// aCountedRelease serves a release's files as aRelease does and counts the requests for each, answering the first
// request for every file with the server's passing failure where the release is flaky, as a busy host answers a
// download now and then.
func aCountedRelease(t *testing.T, files map[string][]byte, tampered, flaky bool) (string, *requests) {
	t.Helper()
	served := http.FileServer(http.Dir(releaseFiles(t, files, tampered)))
	counted := &requests{paths: map[string]int{}}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		counted.mu.Lock()
		counted.paths[r.URL.Path]++
		first := counted.paths[r.URL.Path] == 1
		counted.mu.Unlock()
		// Answer the first request for a file with a failure that passes, where the release is flaky
		if flaky && first {
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		served.ServeHTTP(w, r)
	}))
	t.Cleanup(s.Close)
	return s.URL, counted
}

// releaseFiles writes a release's files with checksums that match them until tampered with, and hands back their
// folder.
func releaseFiles(t *testing.T, files map[string][]byte, tampered bool) string {
	t.Helper()
	dir := t.TempDir()
	sums := ""
	// Write every file with its line in the checksums
	for name, data := range files {
		sum := sha256.Sum256(data)
		digest := hex.EncodeToString(sum[:])
		// Break the checksum where the test plays a tampered download
		if tampered {
			digest = strings.Repeat("0", 64)
		}
		sums += digest + "  " + name + "\n"
		// Stop when a file stays unwritten
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatalf("Setup: %v", err)
		}
	}
	sums += strings.Repeat("1", 64) + "  install.ps1\n"
	// Stop when the checksums stay unwritten
	if err := os.WriteFile(filepath.Join(dir, "checksums.txt"), []byte(sums), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return dir
}

// stubs are the release's Windows files for both architectures, each standing in for its program.
func stubs() map[string][]byte {
	files := map[string][]byte{}
	// Name a stub for every Windows file a release ships
	for _, name := range []string{"o3s-windows-amd64.exe", "o3s-windows-arm64.exe", "o3sw-windows-amd64.exe", "o3sw-windows-arm64.exe"} {
		files[name] = []byte(name)
	}
	return files
}

// built builds o3s at a release's version and its launcher for this machine, under the names a release gives them.
func built(t *testing.T) map[string][]byte {
	t.Helper()
	dir := t.TempDir()
	builds := []struct{ name, ldflags, pkg string }{
		{"o3s-windows-" + runtime.GOARCH + ".exe", "-X main.version=" + fixture.Version, "./cmd/o3s"},
		{"o3sw-windows-" + runtime.GOARCH + ".exe", "-H=windowsgui", "./cmd/o3sw"},
	}
	files := map[string][]byte{}
	// Build every program
	for _, b := range builds {
		path := filepath.Join(dir, b.name)
		// Stop when a program fails to build
		if out, err := stacktest.GoBuild(t, nil, "-ldflags="+b.ldflags, "-o", path, b.pkg); err != nil {
			t.Fatalf("Setup: build %s: %v\n%s", b.pkg, err, out)
		}
		data, err := os.ReadFile(path)
		// Stop when a built program fails to read
		if err != nil {
			t.Fatalf("Setup: %v", err)
		}
		files[b.name] = data
	}
	return files
}

// holding builds the holder under both names a release gives its Windows programs, for a release whose o3s runs
// until the test lets it go.
func holding(t *testing.T) map[string][]byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "holder.exe")
	// Stop when the holder fails to build
	if out, err := stacktest.GoBuild(t, nil, "-o", path, "./test/installps1/testdata/holder"); err != nil {
		t.Fatalf("Setup: build the holder: %v\n%s", err, out)
	}
	data, err := os.ReadFile(path)
	// Stop when the built holder fails to read
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return map[string][]byte{"o3s-windows-" + runtime.GOARCH + ".exe": data, "o3sw-windows-" + runtime.GOARCH + ".exe": data}
}

// aFeed serves a releases feed that lists releases newest first, as GitHub's releases.atom does, beside a releases
// page whose latest address leads to the latest release given, and answers that it has none where that stays empty,
// and points the installer at both.
func aFeed(t *testing.T, latest string, versions ...string) {
	t.Helper()
	var feed strings.Builder
	feed.WriteString("<feed>\n")
	// List every release under its tag
	for _, v := range versions {
		feed.WriteString(`<link href="https://github.com/` + release.Repo + `/releases/tag/v` + v + `"/>` + "\n")
	}
	feed.WriteString("</feed>\n")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /releases.atom", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(feed.String()))
	})
	mux.HandleFunc("GET /releases/latest", func(w http.ResponseWriter, r *http.Request) {
		// Answer that the page has no latest release where the test names none
		if latest == "" {
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, "/releases/tag/v"+latest, http.StatusFound)
	})
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	t.Setenv("O3S_RELEASES_FEED", s.URL+"/releases.atom")
	t.Setenv("O3S_RELEASES_URL", s.URL+"/releases")
}

// install runs install.ps1 with its options against a release into a folder, on a machine of an architecture where
// Windows names none, leaving the user's PATH as it is.
func install(t *testing.T, ps, url, dir, arch string, options ...string) (string, error) {
	t.Helper()
	args := append([]string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", script, "-NoPathUpdate"}, options...)
	cmd := exec.CommandContext(t.Context(), ps, args...)
	cmd.Env = append(os.Environ(), "O3S_RELEASE_URL="+url, "O3S_INSTALL_DIR="+dir, "PROCESSOR_ARCHITECTURE="+arch)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// o3s and its launcher land side by side in the install folder as the release built them, with the hints a user needs
// next.
func TestInstallPutsTheBinaryAndItsLauncherInPlace(t *testing.T) {
	onWindows(t)
	ps := powerShell(t)
	files := built(t)
	dir := filepath.Join(t.TempDir(), "bin")

	out, err := install(t, ps, aRelease(t, files, false), dir, "")

	// Stop when the install fails
	if err != nil {
		t.Fatalf("install.ps1 = %v\n%s", err, out)
	}
	// Require each program as the release built it
	for name, want := range map[string]string{"o3s.exe": "o3s-windows-" + runtime.GOARCH + ".exe", "o3sw.exe": "o3sw-windows-" + runtime.GOARCH + ".exe"} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		// Report a program missing or other than the release's
		if err != nil || string(got) != string(files[want]) {
			t.Errorf("install.ps1 left %s as %d bytes, %v, want the release's %s", name, len(got), err, want)
		}
	}
	// Require every line a user needs next
	for _, want := range []string{"Installed o3s version " + fixture.Version, "Add " + dir + " to your PATH", "gh attestation verify " + filepath.Join(dir, "o3sw.exe"), "--signer-workflow " + release.Repo + "/.github/workflows/publish.yaml", "o3s init"} {
		// Report a line the output lacks
		if !strings.Contains(out, want) {
			t.Errorf("install.ps1 output lacks %q:\n%s", want, out)
		}
	}
}

// A second install puts its programs in place while the o3s of the first one runs, as a home's host process holds it,
// and names the program that keeps running the release before.
func TestInstallReplacesAProgramThatRuns(t *testing.T) {
	onWindows(t)
	ps := powerShell(t)
	files := built(t)
	dir := filepath.Join(t.TempDir(), "bin")
	first, err := install(t, ps, aRelease(t, holding(t), false), dir, "")
	// Stop when the first install fails
	if err != nil {
		t.Fatalf("Setup: install.ps1 = %v\n%s", err, first)
	}
	running := exec.CommandContext(t.Context(), filepath.Join(dir, "o3s.exe"))
	input, err := running.StdinPipe()
	// Stop when the installed program's input stays unmade
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Stop when the installed program fails to start
	if err := running.Start(); err != nil {
		t.Fatalf("Setup: start the installed o3s: %v", err)
	}
	t.Cleanup(func() {
		_ = input.Close()
		_ = running.Wait()
	})

	out, err := install(t, ps, aRelease(t, files, false), dir, "")

	// Stop when the second install fails
	if err != nil {
		t.Fatalf("install.ps1 over a running o3s = %v\n%s", err, out)
	}
	got, err := os.ReadFile(filepath.Join(dir, "o3s.exe"))
	// Require the release's o3s in place of the running one
	if err != nil || string(got) != string(files["o3s-windows-"+runtime.GOARCH+".exe"]) {
		t.Errorf("install.ps1 over a running o3s left o3s.exe as %d bytes, %v, want the release's", len(got), err)
	}
	// Require the hint that the running program keeps the release before
	if want := filepath.Join(dir, "o3s.exe") + " keeps running the release before"; !strings.Contains(out, want) {
		t.Errorf("install.ps1 output lacks %q:\n%s", want, out)
	}
}

// -Rc takes the newest release in the feed as o3s-rc.exe, beside the launcher every channel shares, and names the
// command that calls it.
func TestInstallTakesTheNewestReleaseAsTheCandidatesChannel(t *testing.T) {
	onWindows(t)
	ps := powerShell(t)
	aFeed(t, fixture.Version, fixture.NextCandidate, fixture.Candidate, fixture.Version)
	dir := filepath.Join(t.TempDir(), "bin")

	out, err := install(t, ps, aRelease(t, built(t), false), dir, "", "-Rc")

	// Stop when the install fails
	if err != nil {
		t.Fatalf("install.ps1 -Rc = %v\n%s", err, out)
	}
	entries, _ := os.ReadDir(dir)
	var names []string
	// Name every file the install left
	for _, e := range entries {
		names = append(names, e.Name())
	}
	// Require the candidates' binary beside the launcher alone
	if !slices.Equal(names, []string{"o3s-rc.exe", "o3sw.exe"}) {
		t.Errorf("install.ps1 -Rc left %q, want o3s-rc.exe and o3sw.exe", names)
	}
	// Require every line that names the release and the command
	for _, want := range []string{"Taking the newest release, " + fixture.NextCandidate, "Next: o3s-rc init"} {
		// Report a line the output lacks
		if !strings.Contains(out, want) {
			t.Errorf("install.ps1 -Rc output lacks %q:\n%s", want, out)
		}
	}
}

// -Version installs a given release as o3s-<version>.exe, which stays at it.
func TestInstallPinsAGivenRelease(t *testing.T) {
	onWindows(t)
	ps := powerShell(t)
	dir := filepath.Join(t.TempDir(), "bin")

	out, err := install(t, ps, aRelease(t, built(t), false), dir, "", "-Version", fixture.Version)

	_, statErr := os.Stat(filepath.Join(dir, "o3s-"+fixture.Version+".exe"))
	// Require the pinned binary under its release's name
	if err != nil || statErr != nil {
		t.Errorf("install.ps1 -Version = %v, binary %v\n%s", err, statErr, out)
	}
	// Require the command that calls it
	if !strings.Contains(out, "Next: o3s-"+fixture.Version+" init") {
		t.Errorf("install.ps1 -Version output lacks the pinned command:\n%s", out)
	}
}

// -Rc beside -Version is turned away, before anything downloads.
func TestInstallTurnsAwayTheCandidatesChannelBesideAGivenRelease(t *testing.T) {
	ps := powerShell(t)
	dir := filepath.Join(t.TempDir(), "bin")

	out, err := install(t, ps, aRelease(t, stubs(), false), dir, "AMD64", "-Rc", "-Version", fixture.Version)

	_, statErr := os.Stat(dir)
	// Require a stop that names both options, with the folder left unmade
	if err == nil || statErr == nil || !strings.Contains(out, "-Rc") || !strings.Contains(out, "-Version") {
		t.Errorf("install.ps1 -Rc -Version = %v, folder %v, want a stop naming both\n%s", err, statErr, out)
	}
}

// -Rc takes the highest release candidate in the feed by semver, whatever the feed's order, above the latest release,
// as o3s update does, and names it before anything installs.
func TestInstallTakesTheHighestReleaseForTheCandidatesChannel(t *testing.T) {
	ps := powerShell(t)
	aFeed(t, fixture.Version, fixture.Version, "nightly", fixture.NextCandidate, fixture.Candidate)
	dir := filepath.Join(t.TempDir(), "bin")

	out, _ := install(t, ps, aRelease(t, stubs(), false), dir, "AMD64", "-Rc")

	// Require the highest release taken
	if !strings.Contains(out, "Taking the newest release, "+fixture.NextCandidate) {
		t.Errorf("install.ps1 -Rc output lacks %s taken:\n%s", fixture.NextCandidate, out)
	}
}

// -Rc takes the latest release over its own candidate, which ranks below it by semver.
func TestInstallTakesTheReleaseOverItsCandidate(t *testing.T) {
	ps := powerShell(t)
	aFeed(t, fixture.NewerVersion, fixture.NextCandidate, fixture.NewerVersion)
	dir := filepath.Join(t.TempDir(), "bin")

	out, _ := install(t, ps, aRelease(t, stubs(), false), dir, "AMD64", "-Rc")

	// Require the release taken
	if !strings.Contains(out, "Taking the newest release, "+fixture.NewerVersion) {
		t.Errorf("install.ps1 -Rc output lacks %s taken:\n%s", fixture.NewerVersion, out)
	}
}

// -Rc leaves a release in the feed aside until it is the latest release, and takes the candidate below it.
func TestInstallLeavesAReleaseAsideUntilItIsTheLatest(t *testing.T) {
	ps := powerShell(t)
	aFeed(t, fixture.Version, fixture.NewerVersion, fixture.NextCandidate)
	dir := filepath.Join(t.TempDir(), "bin")

	out, _ := install(t, ps, aRelease(t, stubs(), false), dir, "AMD64", "-Rc")

	// Require the candidate taken
	if !strings.Contains(out, "Taking the newest release, "+fixture.NextCandidate) {
		t.Errorf("install.ps1 -Rc output lacks %s taken:\n%s", fixture.NextCandidate, out)
	}
}

// -Rc stops where the latest release stays unknown, whatever the feed names, and names the releases page.
func TestInstallNeedsTheLatestForTheCandidatesChannel(t *testing.T) {
	ps := powerShell(t)
	aFeed(t, "", fixture.NewerVersion, fixture.NextCandidate)
	dir := filepath.Join(t.TempDir(), "bin")

	out, err := install(t, ps, aRelease(t, stubs(), false), dir, "AMD64", "-Rc")

	_, statErr := os.Stat(dir)
	// Require a stop that names the latest release, with the folder left unmade
	if err == nil || statErr == nil || !strings.Contains(out, "no latest release") {
		t.Errorf("install.ps1 -Rc without a latest release = %v, folder %v, want a stop naming the page\n%s", err, statErr, out)
	}
}

// The installed binary carries no mark of the web, so Windows runs it without asking.
func TestInstallLeavesNoMarkOfTheWeb(t *testing.T) {
	onWindows(t)
	ps := powerShell(t)
	dir := filepath.Join(t.TempDir(), "bin")

	out, err := install(t, ps, aRelease(t, built(t), false), dir, "")

	// Stop when the install fails
	if err != nil {
		t.Fatalf("install.ps1 = %v\n%s", err, out)
	}
	// Require each program to hold its data alone, free of the stream Windows marks downloads with
	for _, name := range []string{"o3s.exe", "o3sw.exe"} {
		cmd := exec.CommandContext(t.Context(), ps, "-NoProfile", "-NonInteractive", "-Command", "(Get-Item -LiteralPath $env:PROGRAM -Stream *).Stream")
		cmd.Env = append(os.Environ(), "PROGRAM="+filepath.Join(dir, name))
		streams, err := cmd.Output()
		// Report a program whose streams differ from its data alone
		if got := strings.Fields(string(streams)); err != nil || len(got) != 1 || got[0] != ":$DATA" {
			t.Errorf("install.ps1 left %s with the streams %q, %v, want :$DATA alone", name, got, err)
		}
	}
}

// A download whose checksum differs stops the install before anything is written.
func TestInstallStopsOnATamperedDownload(t *testing.T) {
	ps := powerShell(t)
	dir := filepath.Join(t.TempDir(), "bin")

	out, err := install(t, ps, aRelease(t, stubs(), true), dir, "AMD64")

	_, statErr := os.Stat(dir)
	// Require the install to stop with the folder left unmade
	if err == nil || statErr == nil {
		t.Errorf("install.ps1 on a tampered download = %v, folder %v, want a stop\n%s", err, statErr, out)
	}
	// Require the reason
	if !strings.Contains(out, "checksums.txt") {
		t.Errorf("install.ps1 output lacks the checksum reason:\n%s", out)
	}
}

// A download that fails once and then passes carries the install on to its checks, each file asked for twice.
func TestInstallRidesOutAPassingDownloadFailure(t *testing.T) {
	ps := powerShell(t)
	dir := filepath.Join(t.TempDir(), "bin")
	url, counted := aCountedRelease(t, stubs(), true, true)

	out, err := install(t, ps, url, dir, "AMD64")

	// Require every file downloaded, the install stopping at the checksums alone
	if err == nil || strings.Contains(out, "failed to download") || !strings.Contains(out, "checksums.txt") {
		t.Errorf("install.ps1 on a flaky release = %v, want every download through to the checksums\n%s", err, out)
	}
	// Require each file asked for once more after its failure, and no more
	for _, name := range []string{"checksums.txt", "o3s-windows-amd64.exe", "o3sw-windows-amd64.exe"} {
		// Report a file asked for another number of times
		if got := counted.of("/" + name); got != 2 {
			t.Errorf("requests for %s = %d, want 2", name, got)
		}
	}
}

// A file the release lacks stops the install on its first answer, which stays.
func TestInstallStopsAtOnceOnAMissingFile(t *testing.T) {
	ps := powerShell(t)
	dir := filepath.Join(t.TempDir(), "bin")
	files := stubs()
	delete(files, "o3sw-windows-amd64.exe")
	url, counted := aCountedRelease(t, files, false, false)

	out, err := install(t, ps, url, dir, "AMD64")

	// Require the install to stop naming the file, asked for once
	if err == nil || !strings.Contains(out, "failed to download o3sw-windows-amd64.exe") || counted.of("/o3sw-windows-amd64.exe") != 1 {
		t.Errorf("install.ps1 on a release without o3sw = %v, %d requests, want a stop on one request\n%s", err, counted.of("/o3sw-windows-amd64.exe"), out)
	}
}

// A machine o3s lacks a binary for is named and turned away.
func TestInstallTurnsAwayAnUnsupportedMachine(t *testing.T) {
	ps := powerShell(t)
	// Leave the check to a machine whose architecture the test plays, since Windows names its own
	if runtime.GOOS == "windows" {
		t.Skip("Windows names the machine's own architecture")
	}
	dir := filepath.Join(t.TempDir(), "bin")

	out, err := install(t, ps, aRelease(t, stubs(), false), dir, "x86")

	// Require a stop that names the architecture
	if err == nil || !strings.Contains(out, "x86") {
		t.Errorf("install.ps1 on x86 = %v, want a stop naming x86\n%s", err, out)
	}
}

// The workflow install.ps1 accepts as the signer lives in the repo, so a rename fails here before it fails every
// install.
func TestTheSignerWorkflowExists(t *testing.T) {
	data, err := os.ReadFile(script)
	// Stop when the script fails to read
	if err != nil {
		t.Fatalf("ReadFile(install.ps1) = %v", err)
	}
	m := regexp.MustCompile(`(?m)^\s*\$signer = "\$repo/(.+)"$`).FindSubmatch(data)
	// Stop when the script lacks a signer pin
	if m == nil {
		t.Fatalf("install.ps1 pins no signer")
	}

	_, err = os.Stat(filepath.Join(repo, string(m[1])))

	// Report a signer the repo lacks
	if err != nil {
		t.Errorf("signer %s: %v", m[1], err)
	}
}

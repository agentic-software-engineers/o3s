// Package install_test runs install.sh against a release served from the test, on a host the test plays.
package install_test

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/release"
)

// script is the installer under test.
const script = "../../install.sh"

// stub stands in for the o3s binary of a release.
const stub = "#!/bin/sh\necho o3s version " + fixture.Version + "\n"

// tools are the commands install.sh may use beyond the ones a test fakes.
var tools = []string{"awk", "cat", "curl", "dirname", "grep", "head", "install", "ln", "mkdir", "mktemp", "rm", "sed", "sh", "sha256sum", "tar", "tr"}

// feed is a releases feed whose newest entry is a release candidate.
const feed = `<feed>
<link href="https://github.com/agentic-software-engineers/o3s/releases/tag/v` + fixture.Candidate + `"/>
<link href="https://github.com/agentic-software-engineers/o3s/releases/tag/v` + fixture.Version + `"/>
</feed>
`

// aRelease serves a release holding the stub for Linux and macOS on amd64 and arm64, and checksums that match it until
// tampered with.
func aRelease(t *testing.T, tampered bool) string {
	t.Helper()
	return aReleaseListedIn(t, tampered, feed)
}

// aReleaseListedIn serves a release as aRelease does, beside a releases feed of the test's own.
func aReleaseListedIn(t *testing.T, tampered bool, feed string) string {
	t.Helper()
	return aReleaseLatestAt(t, tampered, feed, fixture.Version)
}

// aReleaseLatestAt serves a release as aReleaseListedIn does, beside a releases page whose latest address leads to the
// release given, and answers that it has none where the version stays empty.
func aReleaseLatestAt(t *testing.T, tampered bool, feed, latest string) string {
	t.Helper()
	dir := t.TempDir()
	sum := sha256.Sum256([]byte(stub))
	digest := hex.EncodeToString(sum[:])
	// Break the checksum where the test plays a tampered download
	if tampered {
		digest = strings.Repeat("0", 64)
	}
	files := map[string]string{"releases.atom": feed}
	sums := ""
	// Serve the stub for every system and architecture a release ships
	for _, asset := range []string{"o3s-linux-amd64", "o3s-linux-arm64", "o3s-darwin-amd64", "o3s-darwin-arm64"} {
		files[asset] = stub
		sums += digest + "  " + asset + "\n"
	}
	files["checksums.txt"] = sums + strings.Repeat("1", 64) + "  install.sh\n"
	// Write every file of the release
	for name, body := range files {
		// Stop when a file stays unwritten
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatalf("Setup: %v", err)
		}
	}
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.Dir(dir)))
	mux.HandleFunc("GET /releases/latest", func(w http.ResponseWriter, r *http.Request) {
		// Answer that the page has no latest release where the test names none
		if latest == "" {
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, "/releases/tag/v"+latest, http.StatusFound)
	})
	mux.HandleFunc("GET /releases/tag/", func(http.ResponseWriter, *http.Request) {})
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s.URL
}

// host is a machine the test plays, with the tools install.sh may use and the fakes it adds.
type host struct {
	home, bin string
	env       []string
}

// aHost builds a host that reports a kernel and an architecture, and runs the fake commands given.
func aHost(t *testing.T, kernel, arch string, fakes map[string]string) host {
	t.Helper()
	h := host{home: t.TempDir(), bin: t.TempDir()}
	// Link every tool the script may use from this machine
	for _, tool := range tools {
		path, err := exec.LookPath(tool)
		// Stop when this machine lacks a tool the script needs
		if err != nil {
			t.Fatalf("Setup: %s: %v", tool, err)
		}
		// Stop when the tool fails to link
		if err := os.Symlink(path, filepath.Join(h.bin, tool)); err != nil {
			t.Fatalf("Setup: %v", err)
		}
	}
	fakes["uname"] = "case \"$1\" in -s) echo " + kernel + " ;; -m) echo " + arch + " ;; esac\n"
	// Write every fake command
	for name, body := range fakes {
		// Stop when a fake stays unwritten
		if err := os.WriteFile(filepath.Join(h.bin, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatalf("Setup: %v", err)
		}
	}
	h.env = []string{"HOME=" + h.home, "PATH=" + h.bin}
	return h
}

// install runs install.sh on the host against a release, skipping the devcontainer CLI.
func (h host) install(t *testing.T, release string) (string, error) {
	t.Helper()
	return h.run(t, release, "--no-devcontainer")
}

// run runs install.sh on the host against a release with the options given.
func (h host) run(t *testing.T, release string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "sh", append([]string{script}, args...)...)
	cmd.Env = append(slices.Clone(h.env), "O3S_RELEASE_URL="+release, "O3S_RELEASES_FEED="+release+"/releases.atom",
		"O3S_RELEASES_URL="+release+"/releases")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// installed reports whether the host holds the stable channel's binary in its install dir.
func (h host) installed() bool {
	return h.holds("o3s-latest")
}

// holds reports whether the host holds an executable binary of a name in its install dir.
func (h host) holds(name string) bool {
	info, err := os.Stat(filepath.Join(h.home, ".local", "bin", name))
	return err == nil && info.Mode()&0o111 != 0
}

// The binary lands executable in ~/.local/bin, with hints for PATH and for verifying it by hand.
func TestInstallPutsTheBinaryInPlace(t *testing.T) {
	h := aHost(t, "Linux", "x86_64", map[string]string{})

	out, err := h.install(t, aRelease(t, false))

	// Stop when the install fails
	if err != nil {
		t.Fatalf("install.sh = %v\n%s", err, out)
	}
	link, _ := os.Readlink(filepath.Join(h.home, ".local", "bin", "o3s"))
	// Require o3s-latest in place, and o3s a link to it
	if !h.installed() || link != "o3s-latest" {
		t.Errorf("install.sh left o3s-latest %v and o3s linking to %q, want both\n%s", h.installed(), link, out)
	}
	// Require every line a user needs next
	for _, want := range []string{"Installed o3s version " + fixture.Version, "export PATH=", "gh attestation verify", "--signer-workflow " + release.Repo + "/.github/workflows/publish.yaml", "o3s init"} {
		// Report a line the output lacks
		if !strings.Contains(out, want) {
			t.Errorf("install.sh output lacks %q:\n%s", want, out)
		}
	}
}

// A download whose checksum differs stops the install before anything is written.
func TestInstallStopsOnATamperedDownload(t *testing.T) {
	h := aHost(t, "Linux", "x86_64", map[string]string{})

	out, err := h.install(t, aRelease(t, true))

	// Require the install to stop
	if err == nil || h.installed() {
		t.Errorf("install.sh on a tampered download = %v, installed %v, want a stop\n%s", err, h.installed(), out)
	}
	// Require the reason
	if !strings.Contains(out, "checksums.txt") {
		t.Errorf("install.sh output lacks the checksum reason:\n%s", out)
	}
}

// A host o3s lacks a binary for is named and turned away.
func TestInstallTurnsAwayAnUnsupportedHost(t *testing.T) {
	tests := []struct{ kernel, arch, want string }{
		{"Linux", "riscv64", "riscv64"},
		{"FreeBSD", "amd64", "FreeBSD"},
	}
	// Check every host
	for _, tt := range tests {
		h := aHost(t, tt.kernel, tt.arch, map[string]string{})

		out, err := h.install(t, aRelease(t, false))

		// Require a stop that names the host
		if err == nil || !strings.Contains(out, tt.want) {
			t.Errorf("install.sh on %s %s = %v, want a stop naming %s\n%s", tt.kernel, tt.arch, err, tt.want, out)
		}
	}
}

// The checksum alone decides the install, the way other installers decide it, and the attestation stays a command the user runs, even where gh is logged in.
func TestInstallLeavesTheAttestationToTheUser(t *testing.T) {
	gh := "echo \"$*\" >> \"$HOME/gh.log\"\nexit 1\n"
	h := aHost(t, "Linux", "x86_64", map[string]string{"gh": gh})

	out, err := h.install(t, aRelease(t, false))

	// Require the install to pass on its checksum alone
	if err != nil || !h.installed() {
		t.Fatalf("install.sh = %v, installed %v, want it installed\n%s", err, h.installed(), out)
	}
	// Require the command that checks the attestation by hand
	if !strings.Contains(out, "gh attestation verify") {
		t.Errorf("install.sh output lacks the command to verify the attestation:\n%s", out)
	}
	// Require gh left alone
	if calls, err := os.ReadFile(filepath.Join(h.home, "gh.log")); err == nil {
		t.Errorf("install.sh ran gh: %s", calls)
	}
}

// A host that lacks xz, which the devcontainer CLI's installer unpacks Node with, is told what to do before anything
// installs.
func TestInstallNamesTheMissingXz(t *testing.T) {
	h := aHost(t, "Linux", "x86_64", map[string]string{})

	out, err := h.run(t, aRelease(t, false))

	// Require a stop that names xz and the way around it
	if err == nil || !strings.Contains(out, "xz") || !strings.Contains(out, "--no-devcontainer") {
		t.Errorf("install.sh without xz = %v, want a stop naming xz and --no-devcontainer\n%s", err, out)
	}
	// Require the host left as it was, so one run after installing xz does it all
	if h.installed() {
		t.Errorf("install.sh without xz installed o3s anyway")
	}
}

// The workflow install.sh accepts as the signer lives in the repo, so a rename fails here before it fails every install.
func TestTheSignerWorkflowExists(t *testing.T) {
	data, err := os.ReadFile(script)
	// Stop when the script fails to read
	if err != nil {
		t.Fatalf("ReadFile(install.sh) = %v", err)
	}
	m := regexp.MustCompile(`(?m)^signer="\$\{repo\}/(.+)"$`).FindSubmatch(data)
	// Stop when the script lacks a signer pin
	if m == nil {
		t.Fatalf("install.sh pins no signer")
	}

	_, err = os.Stat(filepath.Join("../..", string(m[1])))

	// Report a signer the repo lacks
	if err != nil {
		t.Errorf("signer %s: %v", m[1], err)
	}
}

// Every download of install.sh runs through its fetch helper, which retries a transient failure.
func TestEveryDownloadRetriesATransientFailure(t *testing.T) {
	data, err := os.ReadFile(script)
	// Stop when the script fails to read
	if err != nil {
		t.Fatalf("ReadFile(install.sh) = %v", err)
	}

	var direct, helper []string
	inHelper := false
	// Sort each command line that runs curl into the helper's and the ones outside it, comments left out
	for n, line := range strings.Split(string(data), "\n") {
		// Track the lines from the helper's opening to its closing brace
		switch {
		case line == "fetch() {":
			inHelper = true
		case inHelper && line == "}":
			inHelper = false
		}
		// Skip a comment and every line whose words hold no curl
		if strings.HasPrefix(strings.TrimSpace(line), "#") || !slices.Contains(strings.Fields(line), "curl") {
			continue
		}
		// Name the line by where it runs curl
		if inHelper {
			helper = append(helper, line)
		} else {
			direct = append(direct, "install.sh:"+strconv.Itoa(n+1))
		}
	}

	// Require every download to run through the helper
	if len(direct) > 0 {
		t.Errorf("curl runs directly at %v, want each download through fetch", direct)
	}
	// Require the helper to retry a transient failure
	if len(helper) != 1 || !strings.Contains(helper[0], "--retry ") {
		t.Errorf("fetch runs curl as %q, want one call with --retry", helper)
	}
}

// A devcontainer CLI o3s installed before is kept, so a second install skips its download.
func TestInstallKeepsTheDevcontainerCLIItInstalled(t *testing.T) {
	h := aHost(t, "Linux", "x86_64", map[string]string{})
	bin := filepath.Join(h.home, ".local", "share", "o3s", "devcontainers", "bin")
	// Stop when the installed CLI stays unwritten
	if err := os.MkdirAll(bin, 0o750); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Stop when the installed CLI stays unwritten
	if err := os.WriteFile(filepath.Join(bin, "devcontainer"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	out, err := h.run(t, aRelease(t, false))

	// Require the install to keep the CLI, though the host lacks what a fresh install of it needs
	if err != nil || !strings.Contains(out, "Found the devcontainer CLI in "+filepath.Dir(bin)) {
		t.Errorf("install.sh with the CLI in place = %v, want it kept\n%s", err, out)
	}
}

// --rc installs the newest release, release candidates included, as o3s-rc, and --version a release as o3s-<version>, each beside o3s-latest.
func TestInstallNamesTheChannelsBinary(t *testing.T) {
	tests := []struct {
		args       []string
		binary     string
		mentioning string
	}{
		{[]string{"--rc"}, "o3s-rc", fixture.Candidate},
		{[]string{"--version", fixture.Version}, "o3s-" + fixture.Version, "o3s-" + fixture.Version + " init"},
	}
	// Install every channel on a fresh host
	for _, tt := range tests {
		h := aHost(t, "Linux", "x86_64", map[string]string{})

		out, err := h.run(t, aRelease(t, false), append(tt.args, "--no-devcontainer")...)

		// Require the channel's binary in place, the stable one left alone
		if err != nil || !h.holds(tt.binary) || h.holds("o3s-latest") {
			t.Errorf("install.sh %v = %v, %s %v, o3s-latest %v\n%s", tt.args, err, tt.binary, h.holds(tt.binary), h.holds("o3s-latest"), out)
		}
		// Require the output to name what it took
		if !strings.Contains(out, tt.mentioning) {
			t.Errorf("install.sh %v output lacks %q:\n%s", tt.args, tt.mentioning, out)
		}
	}
}

// unordered is a releases feed whose first entry falls below a release after it, as a patch published after a release
// candidate leaves it, with a stray tag among them.
const unordered = `<feed>
<link href="https://github.com/agentic-software-engineers/o3s/releases/tag/v` + fixture.Version + `"/>
<link href="https://github.com/agentic-software-engineers/o3s/releases/tag/nightly"/>
<link href="https://github.com/agentic-software-engineers/o3s/releases/tag/v` + fixture.NextCandidate + `"/>
<link href="https://github.com/agentic-software-engineers/o3s/releases/tag/v` + fixture.Candidate + `"/>
</feed>
`

// --rc takes the highest release candidate in the feed by semver, whatever the feed's order, above the latest release,
// as o3s update does.
func TestInstallTakesTheHighestReleaseForTheCandidatesChannel(t *testing.T) {
	h := aHost(t, "Linux", "x86_64", map[string]string{})

	out, err := h.run(t, aReleaseListedIn(t, false, unordered), "--rc", "--no-devcontainer")

	// Require the highest release taken
	if err != nil || !strings.Contains(out, "Taking the newest release, "+fixture.NextCandidate+"\n") {
		t.Errorf("install.sh --rc = %v, want %s taken\n%s", err, fixture.NextCandidate, out)
	}
}

// beside is a releases feed that lists a release candidate before the release it leads to.
const beside = `<feed>
<link href="https://github.com/agentic-software-engineers/o3s/releases/tag/v` + fixture.NextCandidate + `"/>
<link href="https://github.com/agentic-software-engineers/o3s/releases/tag/v` + fixture.NewerVersion + `"/>
</feed>
`

// --rc takes the latest release over its own candidate, which ranks below it by semver.
func TestInstallTakesTheReleaseOverItsCandidate(t *testing.T) {
	h := aHost(t, "Linux", "x86_64", map[string]string{})

	out, err := h.run(t, aReleaseLatestAt(t, false, beside, fixture.NewerVersion), "--rc", "--no-devcontainer")

	// Require the release taken
	if err != nil || !strings.Contains(out, "Taking the newest release, "+fixture.NewerVersion+"\n") {
		t.Errorf("install.sh --rc = %v, want %s taken\n%s", err, fixture.NewerVersion, out)
	}
}

// --rc leaves a release in the feed aside until it is the latest release, and takes the candidate below it.
func TestInstallLeavesAReleaseAsideUntilItIsTheLatest(t *testing.T) {
	h := aHost(t, "Linux", "x86_64", map[string]string{})

	out, err := h.run(t, aReleaseListedIn(t, false, beside), "--rc", "--no-devcontainer")

	// Require the candidate taken
	if err != nil || !strings.Contains(out, "Taking the newest release, "+fixture.NextCandidate+"\n") {
		t.Errorf("install.sh --rc = %v, want %s taken\n%s", err, fixture.NextCandidate, out)
	}
}

// --rc stops where the latest release stays unknown, whatever the feed names, and installs nothing.
func TestInstallNeedsTheLatestForTheCandidatesChannel(t *testing.T) {
	h := aHost(t, "Linux", "x86_64", map[string]string{})

	out, err := h.run(t, aReleaseLatestAt(t, false, beside, ""), "--rc", "--no-devcontainer")

	// Require a stop that names the latest release, with nothing installed
	if err == nil || h.holds("o3s-rc") || !strings.Contains(out, "no latest release") {
		t.Errorf("install.sh --rc without a latest release = %v, o3s-rc %v, want a stop\n%s", err, h.holds("o3s-rc"), out)
	}
}

// A Mac gets the binary built for it, under the same names as on Linux.
func TestInstallPutsTheMacBinaryInPlace(t *testing.T) {
	h := aHost(t, "Darwin", "arm64", map[string]string{})

	out, err := h.install(t, aRelease(t, false))

	// Require the stable channel's binary in place
	if err != nil || !h.installed() {
		t.Errorf("install.sh on Darwin arm64 = %v, installed %v, want o3s-latest\n%s", err, h.installed(), out)
	}
}

// The flag of the VM's preview reads as it stands, so a script written for it installs o3s.
func TestInstallTakesThePreviewFlagAsItStands(t *testing.T) {
	h := aHost(t, "Linux", "x86_64", map[string]string{})

	out, err := h.run(t, aRelease(t, false), "--no-devcontainer", "--preview")

	// Require o3s in place
	if err != nil || !h.installed() {
		t.Errorf("install.sh --preview = %v, installed %v, want o3s-latest\n%s", err, h.installed(), out)
	}
}

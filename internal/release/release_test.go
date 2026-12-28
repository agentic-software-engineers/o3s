package release_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/release"
	"github.com/agentic-software-engineers/o3s/internal/report"
)

// latest is the release the releases page offers as the newest.
const latest = fixture.NewerVersion

// binary stands in for the o3s binary of the latest release.
const binary = "#!/bin/sh\necho o3s version " + latest + "\n"

// asset is the name the release gives this host's binary.
var asset = func() string {
	name := "o3s-" + runtime.GOOS + "-" + runtime.GOARCH
	// Name a Windows binary the way Windows finds a program
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}()

// guest is the name the release gives the binary of a Linux VM on this host.
var guest = "o3s-linux-" + runtime.GOARCH

// macOS and macOSGuest are the binaries of an Apple silicon host and of the Linux VM it runs, and windows and launcher
// the binary and the launcher of a Windows host on amd64.
const (
	macOS      = "o3s-darwin-arm64"
	macOSGuest = "o3s-linux-arm64"
	windows    = "o3s-windows-amd64.exe"
	launcher   = "o3sw-windows-amd64.exe"
)

// binaryOf stands in for the latest release's binary under an asset's name, each one telling its system apart.
func binaryOf(name string) string {
	return binary + "# " + name + "\n"
}

// aRelease serves a releases page whose newest is the latest release, with the binaries of this host, of an Apple
// silicon host and its VM and of a Windows host with its launcher, and checksums that match them until tampered with.
func aRelease(t *testing.T, tampered bool) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /latest", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/tag/v"+latest, http.StatusFound)
	})
	var sums strings.Builder
	// Serve every binary once with its line in the checksums
	for _, name := range slices.Compact(slices.Sorted(slices.Values([]string{asset, guest, launcher, macOS, macOSGuest, windows}))) {
		data := binaryOf(name)
		sum := sha256.Sum256([]byte(data))
		digest := hex.EncodeToString(sum[:])
		// Break the checksum where the test plays a tampered download
		if tampered {
			digest = strings.Repeat("0", 64)
		}
		sums.WriteString(digest + "  " + name + "\n")
		mux.HandleFunc("GET /download/v"+latest+"/"+name, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(data))
		})
	}
	sums.WriteString(strings.Repeat("1", 64) + "  install.sh\n")
	mux.HandleFunc("GET /download/v"+latest+"/checksums.txt", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(sums.String()))
	})
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	t.Setenv("O3S_RELEASES_URL", s.URL)
}

// The latest release is read from where the releases page redirects.
func TestLatestReadsTheRedirect(t *testing.T) {
	aRelease(t, false)

	got, err := release.Latest(t.Context())

	// Report a version that differs
	if err != nil || got != latest {
		t.Errorf("Latest() = %q, %v, want %s", got, err, latest)
	}
}

// A download that matches its checksum lands in the folder given.
func TestFetchKeepsAMatchingBinary(t *testing.T) {
	aRelease(t, false)

	dl, err := release.Fetch(t.Context(), release.Current(), latest, t.TempDir())
	path := dl.Binary

	// Stop when the download fails
	if err != nil {
		t.Fatalf("Fetch() = %v", err)
	}
	data, err := os.ReadFile(path)
	// Require the release's binary
	if err != nil || string(data) != binaryOf(asset) {
		t.Errorf("Fetch() wrote %q, %v, want the release's binary", data, err)
	}
}

// A release's binary streams to its file, the step that runs moving on by its bytes.
func TestFetchMovesTheRunningStepOnByTheBinarysBytes(t *testing.T) {
	aRelease(t, false)
	var events []report.Event
	r := report.New(func(e report.Event) { events = append(events, e) }, func() {})
	r.Start(fixture.StepKey, fixture.StepTitle)

	_, err := release.Fetch(report.WithReporter(t.Context(), r), release.Current(), latest, t.TempDir())

	var b report.Board
	// Take every event onto a board
	for _, e := range events {
		b = b.Apply(e)
	}
	row := b.Rows()[0]
	// Require every byte of the binary counted
	if want := int64(len(binaryOf(asset))); err != nil || row.Count != want || row.Total != want {
		t.Errorf("Fetch() = %v, row = %+v, want %d bytes of %d", err, row, want, want)
	}
}

// A Windows host on arm64 boots the base image the release builds for arm64.
func TestImageAssetIsTheBaseImageOfTheHostsArchitecture(t *testing.T) {
	got := release.Platform{OS: "windows", Arch: "arm64"}.ImageAsset()

	// Require the arm64 image under the name the release publishes it by
	if got != "o3s-vm-arm64.raw.zst" {
		t.Errorf("ImageAsset() = %q, want %q", got, "o3s-vm-arm64.raw.zst")
	}
}

// A macOS host updates to the release's macOS binary, the one its own system runs.
func TestFetchTakesTheBinaryOfItsOwnSystem(t *testing.T) {
	aRelease(t, false)

	dl, err := release.Fetch(t.Context(), release.Platform{OS: "darwin", Arch: "arm64"}, latest, t.TempDir())
	path := dl.Binary

	// Stop when the download fails
	if err != nil {
		t.Fatalf("Fetch() = %v", err)
	}
	data, err := os.ReadFile(path)
	got := []string{filepath.Base(path), string(data)}
	want := []string{macOS, binaryOf(macOS)}
	// Require the macOS binary under its own name
	if diff := cmp.Diff(want, got); err != nil || diff != "" {
		t.Errorf("Fetch() = %v (-want +got):\n%s", err, diff)
	}
}

// A Windows host updates to the release's Windows binary, named as Windows names a program.
func TestFetchTakesTheWindowsBinaryByItsProgramName(t *testing.T) {
	aRelease(t, false)

	dl, err := release.Fetch(t.Context(), release.Platform{OS: "windows", Arch: "amd64"}, latest, t.TempDir())
	path := dl.Binary

	// Stop when the download fails
	if err != nil {
		t.Fatalf("Fetch() = %v", err)
	}
	data, err := os.ReadFile(path)
	got := []string{filepath.Base(path), string(data)}
	want := []string{windows, binaryOf(windows)}
	// Require the Windows binary under its own name
	if diff := cmp.Diff(want, got); err != nil || diff != "" {
		t.Errorf("Fetch() = %v (-want +got):\n%s", err, diff)
	}
}

// A Windows host takes the release's launcher along with its binary, from the same release and checksums.
func TestFetchTakesTheLauncherAlongOnWindows(t *testing.T) {
	aRelease(t, false)

	dl, err := release.Fetch(t.Context(), release.Platform{OS: "windows", Arch: "amd64"}, latest, t.TempDir())

	// Stop when the download fails
	if err != nil {
		t.Fatalf("Fetch() = %v", err)
	}
	data, err := os.ReadFile(dl.Launcher)
	got := []string{filepath.Base(dl.Launcher), string(data)}
	want := []string{launcher, binaryOf(launcher)}
	// Require the launcher under its own name
	if diff := cmp.Diff(want, got); err != nil || diff != "" {
		t.Errorf("Fetch() launcher = %v (-want +got):\n%s", err, diff)
	}
}

// A host other than Windows takes its binary alone, since its service manager runs o3s itself.
func TestFetchLeavesTheLauncherOffWindows(t *testing.T) {
	aRelease(t, false)

	dl, err := release.Fetch(t.Context(), release.Platform{OS: "darwin", Arch: "arm64"}, latest, t.TempDir())

	// Require the binary alone
	if err != nil || dl.Binary == "" || dl.Launcher != "" {
		t.Errorf("Fetch() = %+v, %v, want the binary alone", dl, err)
	}
}

// A download whose checksum differs is turned away.
func TestFetchTurnsAwayATamperedBinary(t *testing.T) {
	aRelease(t, true)

	_, err := release.Fetch(t.Context(), release.Current(), latest, t.TempDir())

	// Require the error that names a checksum mismatch
	if !errors.Is(err, release.ErrChecksum) {
		t.Errorf("Fetch() = %v, want ErrChecksum", err)
	}
}

// The hand check names the binary, this repo and the workflow that signs its releases.
func TestVerifyHintNamesThePublishWorkflow(t *testing.T) {
	got := release.VerifyHint("/tmp/o3s")

	want := "gh attestation verify /tmp/o3s --repo " + release.Repo + " --signer-workflow " + release.Repo + "/.github/workflows/publish.yaml"
	// Report a command that checks against something else
	if got != want {
		t.Errorf("VerifyHint() = %q, want %q", got, want)
	}
}

// Versions compare by semver precedence (semver.org, section 11): number by number, and a release candidate below its release.
func TestNewerComparesVersions(t *testing.T) {
	tests := []struct {
		a, b string
		want bool
	}{
		{"1.0.1", "1.0.0", true},
		{"1.1.0", "1.0.9", true},
		{"2.0.0", "1.99.99", true},
		{"1.10.0", "1.9.0", true},
		{"1.0.0", "1.0.0", false},
		{"1.0.0", "1.0.1", false},
		{"1.0.0-rc.2", "1.0.0-rc.1", true},
		{"1.0.0-rc.10", "1.0.0-rc.2", true},
		{"1.0.0", "1.0.0-rc.1", true},
		{"1.0.0-rc.1", "0.9.9", true},
		{"1.0.0-rc.1", "1.0.0", false},
	}
	// Check every pair
	for _, tt := range tests {
		// Report an order that differs
		if got := release.Newer(tt.a, tt.b); got != tt.want {
			t.Errorf("Newer(%s, %s) = %v, want %v", tt.a, tt.b, got, tt.want)
		}
	}
}

// Replacing puts the new binary at the old one's path, executable.
func TestReplaceSwapsTheBinary(t *testing.T) {
	dir := t.TempDir()
	old, src := filepath.Join(dir, "o3s"), filepath.Join(dir, "new")
	// Stop when either binary stays unwritten
	if err := os.WriteFile(old, []byte("old"), 0o755); err != nil { //nolint:gosec // the test plays a binary
		t.Fatalf("Setup: %v", err)
	}
	// Stop when the new binary stays unwritten
	if err := os.WriteFile(src, []byte(binary), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	err := release.Replace(release.Current(), old, src)

	// Stop when the swap fails
	if err != nil {
		t.Fatalf("Replace() = %v", err)
	}
	data, _ := os.ReadFile(old)
	info, _ := os.Stat(old)
	// Require the new binary in place
	if string(data) != binary {
		t.Errorf("Replace() left %q, want the new binary", data)
	}
	// Require it executable where the system keeps a mode for it
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o755 {
		t.Errorf("Replace() left mode %v, want 0755", info.Mode().Perm())
	}
}

// A release names three numbers and maybe a release candidate, and a build outside a release names something else.
func TestIsReleaseKnowsReleaseCandidates(t *testing.T) {
	tests := []struct {
		version string
		want    bool
	}{
		{fixture.Version, true},
		{fixture.Candidate, true},
		{"dev", false},
		{fixture.DevBuild, false},
		{"1.0", false},
	}
	// Check every version
	for _, tt := range tests {
		// Report a version read otherwise
		if got := release.IsRelease(tt.version); got != tt.want {
			t.Errorf("IsRelease(%s) = %v, want %v", tt.version, got, tt.want)
		}
	}
}

// A dev build takes its release files from the folder O3S_RELEASE_URL names, and asks for one where it is unset.
func TestFolderOfADevBuild(t *testing.T) {
	t.Setenv("O3S_RELEASE_URL", "")

	_, unset := release.Folder("dev")
	t.Setenv("O3S_RELEASE_URL", "file:///tmp/release/")
	got, set := release.Folder("dev")

	// Require a dev build turned away for lacking a folder, and the named folder taken as it is once set
	if !errors.Is(unset, release.ErrNoFolder) || set != nil || got != "file:///tmp/release" {
		t.Errorf("Folder(dev) = %v unset, %q, %v once set, want ErrNoFolder and then file:///tmp/release", unset, got, set)
	}
}

// A release build takes its files from the release's own downloads.
func TestFolderOfARelease(t *testing.T) {
	t.Setenv("O3S_RELEASE_URL", "")
	t.Setenv("O3S_RELEASES_URL", "https://example.test/releases")

	got, err := release.Folder(latest)

	// Require the release's download folder
	if err != nil || got != "https://example.test/releases/download/v"+latest {
		t.Errorf("Folder(%s) = %q, %v, want its download folder", latest, got, err)
	}
}

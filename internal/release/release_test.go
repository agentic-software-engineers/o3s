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
)

// latest is the release the releases page offers as the newest.
const latest = fixture.NewerVersion

// binary stands in for the o3s binary of the latest release.
const binary = "#!/bin/sh\necho o3s version " + latest + "\n"

// asset is the name the release gives this host's binary.
var asset = "o3s-" + runtime.GOOS + "-" + runtime.GOARCH

// guest is the name the release gives the binary of a Linux VM on this host.
var guest = "o3s-linux-" + runtime.GOARCH

// macOS and macOSGuest are the binaries of an Apple silicon host and of the Linux VM it runs.
const (
	macOS      = "o3s-darwin-arm64"
	macOSGuest = "o3s-linux-arm64"
)

// binaryOf stands in for the latest release's binary under an asset's name, each one telling its system apart.
func binaryOf(name string) string {
	return binary + "# " + name + "\n"
}

// aRelease serves a releases page whose newest is the latest release, with the binaries of this host and of an Apple
// silicon host and its VM, and checksums that match them until tampered with.
func aRelease(t *testing.T, tampered bool) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /latest", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/tag/v"+latest, http.StatusFound)
	})
	var sums strings.Builder
	// Serve every binary once with its line in the checksums
	for _, name := range slices.Compact(slices.Sorted(slices.Values([]string{asset, guest, macOS, macOSGuest}))) {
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

	path, err := release.Fetch(t.Context(), latest, t.TempDir())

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

// A macOS host updates to the release's macOS binary, the one its own system runs.
func TestFetchTakesTheBinaryOfItsOwnSystem(t *testing.T) {
	release.AHost(t, "darwin", "arm64")
	aRelease(t, false)

	path, err := release.Fetch(t.Context(), latest, t.TempDir())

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

// A download whose checksum differs is turned away.
func TestFetchTurnsAwayATamperedBinary(t *testing.T) {
	aRelease(t, true)

	_, err := release.Fetch(t.Context(), latest, t.TempDir())

	// Require the error that names a checksum mismatch
	if !errors.Is(err, release.ErrChecksum) {
		t.Errorf("Fetch() = %v, want ErrChecksum", err)
	}
}

// The hand check names the binary, this repo and the workflow that signs its releases.
func TestVerifyHintNamesThePublishWorkflow(t *testing.T) {
	got := release.VerifyHint("/tmp/o3s")

	want := "gh attestation verify /tmp/o3s --repo agentic-software-engineers/o3s --signer-workflow agentic-software-engineers/o3s/.github/workflows/publish.yaml"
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

	err := release.Replace(old, src)

	// Stop when the swap fails
	if err != nil {
		t.Fatalf("Replace() = %v", err)
	}
	data, _ := os.ReadFile(old)
	info, _ := os.Stat(old)
	// Require the new binary in place, executable
	if string(data) != binary || info.Mode().Perm() != 0o755 {
		t.Errorf("Replace() left %q with mode %v, want the new binary with 0755", data, info.Mode().Perm())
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
	// Require a dev build turned away for lacking a folder
	if _, err := release.Folder("dev"); !errors.Is(err, release.ErrNoFolder) {
		t.Errorf("Folder(dev) = %v, want ErrNoFolder", err)
	}
	t.Setenv("O3S_RELEASE_URL", "file:///tmp/release/")
	// Require the named folder taken as it is
	if got, err := release.Folder("dev"); err != nil || got != "file:///tmp/release" {
		t.Errorf("Folder(dev) = %q, %v, want file:///tmp/release", got, err)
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

// aFolder lays out release files with their checksums in a local folder and hands back the folder.
func aFolder(t *testing.T, files map[string]string) string {
	t.Helper()
	src := t.TempDir()
	var sums strings.Builder
	// Lay out every release file with its checksum
	for name, data := range files {
		// Stop when a file stays unwritten
		if err := os.WriteFile(filepath.Join(src, name), []byte(data), 0o600); err != nil {
			t.Fatalf("Setup: %v", err)
		}
		sum := sha256.Sum256([]byte(data))
		sums.WriteString(hex.EncodeToString(sum[:]) + "  " + name + "\n")
	}
	// Stop when the checksums stay unwritten
	if err := os.WriteFile(filepath.Join(src, "checksums.txt"), []byte(sums.String()), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return src
}

// A bundle copies the binary and install.sh from a local folder, and turns away a file that differs from the checksums.
func TestBundleChecksEveryFile(t *testing.T) {
	src := aFolder(t, map[string]string{guest: binary, "install.sh": "#!/bin/sh\n"})
	dst := t.TempDir()

	err := release.Bundle(t.Context(), "file://"+filepath.ToSlash(src), dst)

	// Stop when the bundle fails
	if err != nil {
		t.Fatalf("Bundle() = %v", err)
	}
	// Require every file in place
	for _, name := range []string{guest, "install.sh", "checksums.txt"} {
		// Name a file the bundle left out
		if _, err := os.Stat(filepath.Join(dst, name)); err != nil {
			t.Errorf("bundle lacks %s: %v", name, err)
		}
	}
	// Stop when the tampered installer stays unwritten
	if err := os.WriteFile(filepath.Join(src, "install.sh"), []byte("#!/bin/sh\necho tampered\n"), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Require a tampered file turned away
	if err := release.Bundle(t.Context(), "file://"+filepath.ToSlash(src), t.TempDir()); !errors.Is(err, release.ErrChecksum) {
		t.Errorf("Bundle() with a tampered install.sh = %v, want ErrChecksum", err)
	}
}

// The bundle a macOS host installs into its VM carries the Linux binary the VM runs.
func TestBundleOfAMacOSHostCarriesTheLinuxBinary(t *testing.T) {
	release.AHost(t, "darwin", "arm64")
	src := aFolder(t, map[string]string{macOS: binaryOf(macOS), macOSGuest: binaryOf(macOSGuest), "install.sh": "#!/bin/sh\n"})
	dst := t.TempDir()

	err := release.Bundle(t.Context(), "file://"+filepath.ToSlash(src), dst)

	// Stop when the bundle fails
	if err != nil {
		t.Fatalf("Bundle() = %v", err)
	}
	entries, err := os.ReadDir(dst)
	var got []string
	// Name every file the bundle holds
	for _, e := range entries {
		got = append(got, e.Name())
	}
	want := []string{"checksums.txt", "install.sh", macOSGuest}
	// Require the Linux binary in place of the host's own
	if diff := cmp.Diff(want, got); err != nil || diff != "" {
		t.Errorf("Bundle() wrote %v (-want +got):\n%s", err, diff)
	}
}

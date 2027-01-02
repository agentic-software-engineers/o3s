// Package release finds, downloads and checks the o3s releases a binary updates itself to.
package release

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"golang.org/x/mod/semver"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
)

const (
	// Owner is the organization that publishes o3s, its images and its features.
	Owner = "agentic-software-engineers"
	// Repo is where o3s is released.
	Repo = Owner + "/o3s"
	// BridgeImage is the image the cage mounts its bridge to the host's sockets from.
	BridgeImage = "ghcr.io/" + Owner + "/o3s-bridge"
	// CageImage is the image every home's cage starts from.
	CageImage = "ghcr.io/" + Owner + "/o3s-cage"
	// NRIImage is the image the cage mounts the plugin from that hands every container inside it the cage's trust.
	NRIImage = "ghcr.io/" + Owner + "/o3s-nri"
	// VMImage is the repository that holds every revision of the releases' VM images.
	VMImage = "ghcr.io/" + Owner + "/o3s-vm"
	// FeatureStore is the store of the features made for o3s.
	FeatureStore = "ghcr.io/" + Owner + "/devcontainer-features"
	// signer is the workflow that signs every release's build attestation.
	signer = Repo + "/.github/workflows/publish.yaml"
)

// ErrChecksum marks a download that differs from its line in the release's checksums.
var ErrChecksum = errors.New("differs from the release's checksums")

// base is where the releases live, the environment's choice for a mirror or a test.
func base() string {
	// Take the address the environment names
	if b := os.Getenv("O3S_RELEASES_URL"); b != "" {
		return strings.TrimSuffix(b, "/")
	}
	return "https://github.com/" + Repo + "/releases"
}

// Platform is a system and architecture a binary runs on, named as Go names them.
type Platform struct {
	// OS is the system, such as linux or windows.
	OS string
	// Arch is the architecture, such as amd64 or arm64.
	Arch string
}

// Current is the platform this binary runs on.
func Current() Platform {
	return Platform{OS: runtime.GOOS, Arch: runtime.GOARCH}
}

// Windows reports whether the platform is Windows, whose running programs keep their files and whose programs end in
// .exe.
func (p Platform) Windows() bool {
	return p.OS == "windows"
}

// Asset is the name a release gives the binary for the platform's own system and architecture.
func (p Platform) Asset() string {
	name := "o3s-" + p.OS + "-" + p.Arch
	// Name a Windows binary the way Windows finds a program, as the release names it
	if p.Windows() {
		name += ".exe"
	}
	return name
}

// LauncherAsset is the name a Windows release gives the windowless launcher for the platform's architecture, which
// Task Scheduler starts the home's host process through.
func (p Platform) LauncherAsset() string {
	return "o3sw-" + p.OS + "-" + p.Arch + ".exe"
}

// GuestAsset is the name a release gives the binary for a Linux guest of the platform's architecture, the one its VM
// runs.
func (p Platform) GuestAsset() string {
	return "o3s-linux-" + p.Arch
}

// ImageAsset is the name a release gives the packed base image a VM of the platform's architecture boots from.
func (p Platform) ImageAsset() string {
	return "o3s-vm-" + p.Arch + ".raw.zst"
}

// Latest reads the newest release's version from where the releases page redirects.
func Latest(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base()+"/latest", nil)
	// Hand back a request that fails to build
	if err != nil {
		return "", err
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	// Hand back releases out of reach
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	tag := path.Base(resp.Header.Get("Location"))
	// Turn away an answer that lacks a release
	if resp.StatusCode/100 != 3 || !strings.HasPrefix(tag, "v") {
		return "", fmt.Errorf("the releases page names no latest release (%s)", resp.Status)
	}
	return strings.TrimPrefix(tag, "v"), nil
}

// Download is a release's files for a platform, each checked against the release's checksums.
type Download struct {
	// Binary is the o3s binary.
	Binary string
	// Launcher is the windowless launcher on Windows, and empty elsewhere.
	Launcher string
}

// Fetch downloads a release's files for a platform into a folder, the binary and on Windows its launcher, and checks
// each against the release's checksums.
func Fetch(ctx context.Context, p Platform, version, dir string) (Download, error) {
	url := base() + "/download/v" + version + "/"
	sums, err := get(ctx, url+"checksums.txt")
	// Hand back checksums that fail to download
	if err != nil {
		return Download{}, err
	}
	var d Download
	d.Binary, err = fetchChecked(ctx, url, version, p.Asset(), sums, dir)
	// Hand back a binary that fails to download or to match its checksum, or the binary alone off Windows
	if err != nil || !p.Windows() {
		return d, err
	}
	d.Launcher, err = fetchChecked(ctx, url, version, p.LauncherAsset(), sums, dir)
	return d, err
}

// fetchChecked downloads a release's file into a folder and checks it against its line in the release's checksums.
func fetchChecked(ctx context.Context, url, version, asset string, sums []byte, dir string) (string, error) {
	data, err := get(ctx, url+asset)
	// Hand back a file that fails to download
	if err != nil {
		return "", err
	}
	want, ok := checksum(sums, asset)
	// Turn away a release whose checksums lack the file
	if !ok {
		return "", fmt.Errorf("checksums.txt of %s names no %s", version, asset)
	}
	sum := sha256.Sum256(data)
	// Turn away a file whose checksum differs
	if hex.EncodeToString(sum[:]) != want {
		return "", fmt.Errorf("%s of %s %w", asset, version, ErrChecksum)
	}
	target := filepath.Join(dir, asset)
	return target, atomicfile.Write(target, data, 0o755)
}

// ErrNoFolder marks a build that lacks a release to take its files from.
var ErrNoFolder = errors.New("a dev build installs o3s into its VM from the folder O3S_RELEASE_URL names, holding o3s-linux-<arch>, install.sh and checksums.txt")

// Folder is where a version's release files live: the folder O3S_RELEASE_URL names, else the release's own downloads.
func Folder(version string) (string, error) {
	// Take the folder the environment names, the one install.sh reads too
	if folder := os.Getenv("O3S_RELEASE_URL"); folder != "" {
		return strings.TrimSuffix(folder, "/"), nil
	}
	// Turn away a build outside every release
	if !IsRelease(version) {
		return "", ErrNoFolder
	}
	return base() + "/download/v" + version, nil
}

// VerifyHint is the command a user runs to check a binary's build attestation by hand.
func VerifyHint(binary string) string {
	return "gh attestation verify " + binary + " --repo " + Repo + " --signer-workflow " + signer
}

// Newer reports whether version a comes after version b by semver, a release candidate below the release it leads to.
func Newer(a, b string) bool {
	// Keep versions outside the releases unranked
	if !IsRelease(a) || !IsRelease(b) {
		return false
	}
	return semver.Compare("v"+a, "v"+b) > 0
}

// get downloads a URL whole, reading a file URL from the local disk.
func get(ctx context.Context, url string) ([]byte, error) {
	// Read a local file the way install.sh's curl reads a file URL
	if local, ok := strings.CutPrefix(url, "file://"); ok {
		return os.ReadFile(filepath.FromSlash(strings.TrimPrefix(local, driveSlash(local))))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	// Hand back a request that fails to build
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	// Hand back a download out of reach
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	// Turn away a download the server lacks
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: %s", url, resp.Status)
	}
	return io.ReadAll(resp.Body)
}

// driveSlash is the slash a file URL puts before a Windows drive letter, which the local path leaves out.
func driveSlash(path string) string {
	// Name the slash before a drive letter such as /C:/
	if len(path) > 2 && path[0] == '/' && path[2] == ':' {
		return "/"
	}
	return ""
}

// checksum finds a file's line in a checksums list.
func checksum(list []byte, name string) (string, bool) {
	sc := bufio.NewScanner(strings.NewReader(string(list)))
	// Look at every line
	for sc.Scan() {
		sum, file, ok := strings.Cut(sc.Text(), "  ")
		// Take the line that names the file
		if ok && file == name {
			return sum, true
		}
	}
	return "", false
}

// candidate matches the pre-release part of a release candidate.
var candidate = regexp.MustCompile(`^-rc\.[0-9]+$`)

// IsRelease reports whether a version names a published release: three numbers, and a release candidate's -rc.N where it is one.
func IsRelease(version string) bool {
	v := "v" + version
	pre := semver.Prerelease(v)
	return semver.Canonical(v) == v && (pre == "" || candidate.MatchString(pre))
}

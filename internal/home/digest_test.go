package home_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/release"
)

// aRelease sets the version and digests a release binary carries, until the test ends.
func aRelease(t *testing.T, version string, digests map[string]string) {
	t.Helper()
	home.Version, home.Digests = version, digests
	t.Cleanup(func() { home.Version, home.Digests = "dev", nil })
}

// aCage sets the pin of the cage image the binary carries, until the test ends.
func aCage(t *testing.T, version, digest string) {
	t.Helper()
	before := home.Cage
	home.Cage = release.Pin{Version: version, Digest: digest}
	t.Cleanup(func() { home.Cage = before })
}

// composeOf reads the compose file of a home.
func composeOf(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, ".devcontainer", "compose.yaml"))
	// Stop when the compose file fails to read
	if err != nil {
		t.Fatalf("ReadFile() = %v", err)
	}
	return string(data)
}

// cageLine is the line a compose file names the cage image on.
func cageLine(tag string) string {
	return "CAGE_IMAGE: " + release.CageImage + ":" + tag + "\n"
}

// A release pins the cage image at the version and digest the binary carries, apart from its own release, and a
// build outside every release or a binary awaiting its first pin keeps the latest cage.
func TestInitPinsTheCageAtItsOwnVersion(t *testing.T) {
	tests := []struct {
		name, version, pin, want string
	}{
		{"a release with a pin", fixture.Version, fixture.CageVersion, cageLine(fixture.CageVersion + "@" + fixture.CageDigest)},
		{"a release candidate with a pin", fixture.Candidate, fixture.CageVersion, cageLine(fixture.CageVersion + "@" + fixture.CageDigest)},
		{"a release without a pin", fixture.Version, "", cageLine("latest")},
		{"a build outside every release", fixture.DevBuild, fixture.CageVersion, cageLine("latest")},
	}
	// Write a home for every binary
	for _, tt := range tests {
		aRelease(t, tt.version, nil)
		digest := ""
		// Carry the digest along with the version it belongs to
		if tt.pin != "" {
			digest = fixture.CageDigest
		}
		aCage(t, tt.pin, digest)

		compose := composeOf(t, anInitializedHome(t))

		// Report a cage line the compose file lacks
		if !strings.Contains(compose, tt.want) {
			t.Errorf("%s: compose lacks %q", tt.name, tt.want)
		}
	}
}

// An update names the cage version a new pin moves to, the digests left out of the display.
func TestImagesShowsTheCageVersionsWithoutDigests(t *testing.T) {
	aRelease(t, fixture.Version, nil)
	aCage(t, fixture.CageVersion, fixture.CageDigest)
	dir := anInitializedHome(t)
	aCage(t, fixture.NewerCageVersion, fixture.NewerCageDigest)

	moved, err := home.Images(dir)

	// Stop when the images fail to read
	if err != nil {
		t.Fatalf("Images() = %v", err)
	}
	want := []home.ImageChange{{Name: "o3s-cage", Old: fixture.CageVersion, New: fixture.NewerCageVersion}}
	// Require the versions alone
	if diff := cmp.Diff(want, moved); diff != "" {
		t.Errorf("Images() (-want +got):\n%s", diff)
	}
}

// A newer release that carries the same cage pin leaves the cage in place, so the home keeps its cage and every
// layer built on it.
func TestImagesKeepsTheCageAcrossReleasesWithTheSamePin(t *testing.T) {
	aRelease(t, fixture.Version, nil)
	aCage(t, fixture.CageVersion, fixture.CageDigest)
	dir := anInitializedHome(t)
	aRelease(t, fixture.NewerVersion, nil)

	moved, err := home.Images(dir)

	// Require the cage unchanged across the releases
	if err != nil || len(moved) != 0 {
		t.Errorf("Images() = %v, %v, want none", moved, err)
	}
}

// A release pins the images the cage mounts its own tools from, each in the mount that carries it.
func TestInitPinsTheMountedImages(t *testing.T) {
	bridgeDigest := "sha256:" + strings.Repeat("c", 64)
	nriDigest := "sha256:" + strings.Repeat("d", 64)
	aRelease(t, fixture.Version, map[string]string{
		"ghcr.io/agentic-software-engineers/o3s-bridge": bridgeDigest,
		"ghcr.io/agentic-software-engineers/o3s-nri":    nriDigest,
	})

	compose := composeOf(t, anInitializedHome(t))

	// Require each mount's source pinned to its release and digest
	for _, want := range []string{
		"image: ghcr.io/agentic-software-engineers/o3s-bridge:" + fixture.Version + "@" + bridgeDigest + "\n",
		"image: ghcr.io/agentic-software-engineers/o3s-nri:" + fixture.Version + "@" + nriDigest + "\n",
	} {
		// Report a mount the compose file lacks
		if !strings.Contains(compose, want) {
			t.Errorf("compose lacks %q", want)
		}
	}
}

// A home on the same release that lacks the digests of its mounted images keeps its images unchanged, and the refresh
// names the compose file that brings the pins.
func TestRefreshBringsTheDigestsToATaggedHome(t *testing.T) {
	aRelease(t, fixture.Version, nil)
	dir := anInitializedHome(t)
	aRelease(t, fixture.Version, map[string]string{release.BridgeImage: "sha256:" + strings.Repeat("c", 64)})

	moved, err := home.Images(dir)
	// Stop when the images fail to read
	if err != nil {
		t.Fatalf("Images() = %v", err)
	}
	changes, err := home.Refresh(dir, false)

	// Stop when the refresh fails
	if err != nil {
		t.Fatalf("Refresh() = %v", err)
	}
	// Require the images unchanged on the same release
	if len(moved) != 0 {
		t.Errorf("Images() = %v, want none", moved)
	}
	// Require the compose file named for the refresh that brings the pin
	if !slices.Contains(paths(changes), "~ compose.yaml") {
		t.Errorf("Refresh() = %v, want ~ compose.yaml", paths(changes))
	}
}

// An image's ref is the one the stack names it by: the cage at its pin and every tool at the release with the digest
// it built, and the latest of each for a build outside every release.
func TestImageRefNamesEachImageAsTheStackDoes(t *testing.T) {
	tests := []struct {
		name, version, image, want string
	}{
		{"the cage of a release", fixture.Version, release.CageImage, release.CageImage + ":" + fixture.CageVersion + "@" + fixture.CageDigest},
		{"a tool of a release", fixture.Version, release.BridgeImage, release.BridgeImage + ":" + fixture.Version + "@" + fixture.CageDigest},
		{"the cage outside every release", fixture.DevBuild, release.CageImage, release.CageImage + ":latest"},
		{"a tool outside every release", fixture.DevBuild, release.BridgeImage, release.BridgeImage + ":latest"},
	}
	// Name every image for every binary
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			aRelease(t, tt.version, map[string]string{release.BridgeImage: fixture.CageDigest})
			aCage(t, fixture.CageVersion, fixture.CageDigest)

			got := home.ImageRef(tt.image)

			// Require the ref the stack names the image by
			if got != tt.want {
				t.Errorf("ImageRef(%s) = %q, want %q", tt.image, got, tt.want)
			}
		})
	}
}

// The cage builds on the cage image at its pin, the ref the release gives it, and names that image nowhere else.
func TestInitBuildsTheCageOnItsPin(t *testing.T) {
	aRelease(t, fixture.Version, nil)
	aCage(t, fixture.CageVersion, fixture.CageDigest)

	compose := composeOf(t, anInitializedHome(t))

	// Require the pinned ref as the base the cage builds on
	if want := "CAGE_IMAGE: " + home.ImageRef(release.CageImage) + "\n"; !strings.Contains(compose, want) {
		t.Errorf("compose lacks %q:\n%s", want, compose)
	}
	// Report the cage image named as a service's image
	if strings.Contains(compose, "image: "+release.CageImage) {
		t.Errorf("compose names the cage image as a service's image:\n%s", compose)
	}
}

// The cage's image trusts the proxy's CA before any feature builds on it: its Dockerfile takes the cert from the
// folder that holds it alone, and compose hands that folder to the build.
func TestInitTrustsTheProxyCABeforeTheFeatures(t *testing.T) {
	dir := anInitializedHome(t)

	dockerfile, err := os.ReadFile(filepath.Join(dir, ".devcontainer", "Dockerfile"))

	// Stop when the Dockerfile stays unwritten
	if err != nil {
		t.Fatalf("ReadFile(Dockerfile) = %v", err)
	}
	var steps []string
	// Take every instruction, past comments and blank lines
	for line := range strings.Lines(string(dockerfile)) {
		// Take a line that holds an instruction
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			steps = append(steps, line)
		}
	}
	want := []string{
		"ARG CAGE_IMAGE",
		"FROM ${CAGE_IMAGE}",
		"COPY --from=proxy ca.crt /usr/local/share/ca-certificates/o3s-proxy-ca.crt",
		"RUN update-ca-certificates",
	}
	// Require the base, then the CA in its trust store, as the steps the features follow
	if diff := cmp.Diff(want, steps); diff != "" {
		t.Errorf("Dockerfile steps (-want +got):\n%s", diff)
	}
	// Require the folder of the cert alone as the build's proxy context
	if compose := composeOf(t, dir); !strings.Contains(compose, "proxy: ${O3S_PROXY_CERT_DIR}\n") {
		t.Errorf("compose lacks the proxy context of the cert's folder:\n%s", compose)
	}
}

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
)

// Digests of a release's images, as a release binary carries them.
var (
	cageDigest  = "sha256:" + strings.Repeat("a", 64)
	newerDigest = "sha256:" + strings.Repeat("b", 64)
)

// aRelease sets the version and digests a release binary carries, until the test ends.
func aRelease(t *testing.T, version string, digests map[string]string) {
	t.Helper()
	home.Version, home.Digests = version, digests
	t.Cleanup(func() { home.Version, home.Digests = "dev", nil })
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

// A release pins each image it carries a well-formed digest for, and tags the rest with its version alone.
func TestInitPinsTheImagesByDigest(t *testing.T) {
	tests := []struct {
		name    string
		digests map[string]string
		want    []string
	}{
		{
			"both digests",
			map[string]string{"ghcr.io/agentic-software-engineers/o3s-cage": cageDigest},
			[]string{"image: ghcr.io/agentic-software-engineers/o3s-cage:" + fixture.Version + "@" + cageDigest + "\n"},
		},
		{
			"no digests",
			nil,
			[]string{"image: ghcr.io/agentic-software-engineers/o3s-cage:" + fixture.Version + "\n"},
		},
		{
			"a malformed digest",
			map[string]string{"ghcr.io/agentic-software-engineers/o3s-cage": "sha256:short"},
			[]string{"image: ghcr.io/agentic-software-engineers/o3s-cage:" + fixture.Version + "\n"},
		},
	}
	// Write a home for every release
	for _, tt := range tests {
		aRelease(t, fixture.Version, tt.digests)

		compose := composeOf(t, anInitializedHome(t))

		// Require every image line
		for _, line := range tt.want {
			// Report a line the compose file lacks
			if !strings.Contains(compose, line) {
				t.Errorf("%s: compose lacks %q", tt.name, line)
			}
		}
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
		"source: ghcr.io/agentic-software-engineers/o3s-bridge:" + fixture.Version + "@" + bridgeDigest + "\n",
		"source: ghcr.io/agentic-software-engineers/o3s-nri:" + fixture.Version + "@" + nriDigest + "\n",
	} {
		// Report a mount the compose file lacks
		if !strings.Contains(compose, want) {
			t.Errorf("compose lacks %q", want)
		}
	}
}

// An update names the tags that move, the digests left out of the display.
func TestImagesShowsTagsWithoutDigests(t *testing.T) {
	aRelease(t, fixture.Version, map[string]string{"ghcr.io/agentic-software-engineers/o3s-cage": cageDigest})
	dir := anInitializedHome(t)
	aRelease(t, fixture.NewerVersion, map[string]string{"ghcr.io/agentic-software-engineers/o3s-cage": newerDigest})

	moved, err := home.Images(dir)

	// Stop when the images fail to read
	if err != nil {
		t.Fatalf("Images() = %v", err)
	}
	want := []home.ImageChange{{Name: "o3s-cage", Old: fixture.Version, New: fixture.NewerVersion}}
	// Require the tags alone
	if diff := cmp.Diff(want, moved); diff != "" {
		t.Errorf("Images() (-want +got):\n%s", diff)
	}
}

// A home on the same release that lacks digests keeps its images unchanged, and the refresh names the compose file
// that brings the pin.
func TestRefreshBringsTheDigestsToATaggedHome(t *testing.T) {
	aRelease(t, fixture.Version, nil)
	dir := anInitializedHome(t)
	aRelease(t, fixture.Version, map[string]string{"ghcr.io/agentic-software-engineers/o3s-cage": cageDigest})

	moved, err := home.Images(dir)
	// Stop when the images fail to read
	if err != nil {
		t.Fatalf("Images() = %v", err)
	}
	changes, err := home.Refresh(dir)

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

// A release candidate pins its images like any release, at its own tag and digest.
func TestInitPinsAReleaseCandidate(t *testing.T) {
	aRelease(t, fixture.Candidate, map[string]string{"ghcr.io/agentic-software-engineers/o3s-cage": cageDigest})

	compose := composeOf(t, anInitializedHome(t))

	// Require the cage at the candidate's tag and digest
	if want := "image: ghcr.io/agentic-software-engineers/o3s-cage:" + fixture.Candidate + "@" + cageDigest + "\n"; !strings.Contains(compose, want) {
		t.Errorf("compose lacks %q", want)
	}
}

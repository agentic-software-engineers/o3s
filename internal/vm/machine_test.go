//go:build linux || darwin || windows || js

package vm

import (
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/release"
)

// A release build makes every VM from its own release's base image, whichever driver makes it.
func TestAReleaseBuildTakesItsOwnReleasesBaseImage(t *testing.T) {
	t.Setenv(imageSetting, "")
	t.Setenv("O3S_RELEASE_URL", "")
	t.Setenv("O3S_RELEASES_URL", "")
	before := release.Version
	release.Version = fixture.Version
	t.Cleanup(func() { release.Version = before })

	got, err := imageURL()

	// Require the base image among the release's downloads
	want := "https://github.com/" + release.Repo + "/releases/download/v" + fixture.Version + "/" + release.Current().ImageAsset()
	if err != nil || got != want {
		t.Errorf("imageURL() = %q, %v, want %q", got, err, want)
	}
}

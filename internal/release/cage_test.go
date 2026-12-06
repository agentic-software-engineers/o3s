package release_test

import (
	"errors"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/release"
)

// A pin file names the cage image's version and digest, its comments and blank lines left aside.
func TestParseCageReadsThePin(t *testing.T) {
	data := "# The cage image o3s pins\n\nCAGE_DIGEST=" + fixture.CageDigest + "\nCAGE_VERSION=" + fixture.CageVersion + "\n"

	got, err := release.ParseCage([]byte(data))

	// Require the version and digest the file names
	if err != nil || got != (release.Pin{Version: fixture.CageVersion, Digest: fixture.CageDigest}) {
		t.Errorf("ParseCage() = %+v, %v, want %s at %s", got, err, fixture.CageVersion, fixture.CageDigest)
	}
}

// A pin file with both values empty reads as a cage image that awaits its first build.
func TestParseCageReadsAnEmptyPin(t *testing.T) {
	got, err := release.ParseCage([]byte("CAGE_DIGEST=\nCAGE_VERSION=\n"))

	// Require an empty pin
	if err != nil || got.Set() {
		t.Errorf("ParseCage() = %+v, %v, want an empty pin", got, err)
	}
}

// A pin file that names a malformed value, half a pin or an unknown key is refused.
func TestParseCageRefusesABrokenPin(t *testing.T) {
	tests := map[string]string{
		"a line without a value":   "CAGE_VERSION\n",
		"a malformed digest":       "CAGE_DIGEST=sha256:short\nCAGE_VERSION=" + fixture.CageVersion + "\n",
		"a version alone":          "CAGE_DIGEST=\nCAGE_VERSION=" + fixture.CageVersion + "\n",
		"a version off the scheme": "CAGE_DIGEST=" + fixture.CageDigest + "\nCAGE_VERSION=" + fixture.Version + "\n",
		"an unknown key":           "CAGE_DIGEST=" + fixture.CageDigest + "\nCAGE_VERSION=" + fixture.CageVersion + "\nOTHER=x\n",
	}
	// Read every broken file
	for name, data := range tests {
		_, err := release.ParseCage([]byte(data))
		// Require the file refused as a broken pin
		if !errors.Is(err, release.ErrPin) {
			t.Errorf("%s: ParseCage() = %v, want %v", name, err, release.ErrPin)
		}
	}
}

// The pin the binary carries reads cleanly.
func TestCageReadsTheEmbeddedPin(t *testing.T) {
	// Require the embedded file well formed
	if _, err := release.Cage(); err != nil {
		t.Errorf("Cage() = %v", err)
	}
}

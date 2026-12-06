package release_test

import (
	"errors"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/release"
)

// ref is the reference a pin file names the fixture's cage image by.
const ref = release.CageImage + ":" + fixture.CageVersion + "@" + fixture.CageDigest

// A pin file names the cage image by one reference, its comments and blank lines left aside.
func TestParseCageReadsThePin(t *testing.T) {
	data := "# The cage image o3s pins\n\nCAGE_IMAGE=" + ref + "\n"

	got, err := release.ParseCage([]byte(data))

	// Require the version and digest the reference names
	if err != nil || got != (release.Pin{Version: fixture.CageVersion, Digest: fixture.CageDigest}) {
		t.Errorf("ParseCage() = %+v, %v, want %s at %s", got, err, fixture.CageVersion, fixture.CageDigest)
	}
}

// A pin names the cage image by the same reference its file holds.
func TestPinRefNamesTheImage(t *testing.T) {
	pin := release.Pin{Version: fixture.CageVersion, Digest: fixture.CageDigest}

	got := pin.Ref()

	// Require the full reference
	if got != ref {
		t.Errorf("Ref() = %q, want %q", got, ref)
	}
}

// A pin file with an empty reference reads as a cage image that awaits its first build.
func TestParseCageReadsAnEmptyPin(t *testing.T) {
	got, err := release.ParseCage([]byte("CAGE_IMAGE=\n"))

	// Require an empty pin
	if err != nil || got.Set() {
		t.Errorf("ParseCage() = %+v, %v, want an empty pin", got, err)
	}
}

// A pin file that names a malformed reference, another image or an unknown key is refused.
func TestParseCageRefusesABrokenPin(t *testing.T) {
	tests := map[string]string{
		"a line without a value":   "CAGE_IMAGE\n",
		"a malformed digest":       "CAGE_IMAGE=" + release.CageImage + ":" + fixture.CageVersion + "@sha256:short\n",
		"a tag alone":              "CAGE_IMAGE=" + release.CageImage + ":" + fixture.CageVersion + "\n",
		"a version off the scheme": "CAGE_IMAGE=" + release.CageImage + ":" + fixture.Version + "@" + fixture.CageDigest + "\n",
		"another image":            "CAGE_IMAGE=" + release.NRIImage + ":" + fixture.CageVersion + "@" + fixture.CageDigest + "\n",
		"an unknown key":           "CAGE_IMAGE=" + ref + "\nOTHER=x\n",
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

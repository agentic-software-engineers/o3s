package registry_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/registry"
)

// vmRepo is the repository a test publishes VM images in, and vmArch the architecture it names.
const (
	vmRepo = "o3s-vm"
	vmArch = "amd64"
)

// The tag homes follow yields the revision it names: its release, its number, the checksum of its packed image, and
// the image itself, read from the registry.
func TestCurrentVMImageReadsTheRevisionTheTagNames(t *testing.T) {
	r := aRegistry(t)
	body := []byte(fixture.PackedImage)
	// Stop when the revision fails to publish
	if err := r.PushVMImage(vmRepo, fixture.Version+"-"+vmArch, fixture.Version, "3", "o3s-vm-"+vmArch+".raw.zst", body); err != nil {
		t.Fatalf("Setup: PushVMImage() = %v", err)
	}
	sum := sha256.Sum256(body)

	img, err := registry.CurrentVMImage(t.Context(), r.Host+"/"+vmRepo, fixture.Version, vmArch)

	// Require the revision the tag names
	if err != nil || img.Sum != hex.EncodeToString(sum[:]) || img.Version != fixture.Version || img.Revision != 3 {
		t.Fatalf("CurrentVMImage() = %+v, %v, want revision 3 of %s with the image's checksum", img, err, fixture.Version)
	}
	rc, err := img.Open()
	// Stop when the image fails to open
	if err != nil {
		t.Fatalf("Open() = %v", err)
	}
	defer rc.Close()
	// Require the image itself
	if got, err := io.ReadAll(rc); err != nil || string(got) != fixture.PackedImage {
		t.Errorf("Open() reads %q, %v, want %q", got, err, fixture.PackedImage)
	}
}

// A release whose tag the registry lacks reads as unpublished, apart from a registry out of reach.
func TestCurrentVMImageTellsAnUnpublishedReleaseApart(t *testing.T) {
	r := aRegistry(t)

	_, err := registry.CurrentVMImage(t.Context(), r.Host+"/"+vmRepo, fixture.Version, vmArch)

	// Require the release to read as unpublished alone
	if !errors.Is(err, registry.ErrUnpublished) || errors.Is(err, registry.ErrOutOfReach) {
		t.Errorf("CurrentVMImage() = %v, want %v", err, registry.ErrUnpublished)
	}
}

// A tag whose revision names another release, no number, or no image of the architecture is turned away.
func TestCurrentVMImageTurnsAwayARevisionThatNamesOtherwise(t *testing.T) {
	file := "o3s-vm-" + vmArch + ".raw.zst"
	tests := []struct {
		name, version, revision, file string
	}{
		{"another release", fixture.NewerVersion, "1", file},
		{"no number", fixture.Version, "", file},
		{"another architecture", fixture.Version, "1", "o3s-vm-arm64.raw.zst"},
	}
	// Check every revision that names otherwise
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := aRegistry(t)
			// Stop when the revision fails to publish
			if err := r.PushVMImage(vmRepo, fixture.Version+"-"+vmArch, tt.version, tt.revision, tt.file, []byte(fixture.PackedImage)); err != nil {
				t.Fatalf("Setup: PushVMImage() = %v", err)
			}

			img, err := registry.CurrentVMImage(t.Context(), r.Host+"/"+vmRepo, fixture.Version, vmArch)

			// Require the revision turned away
			if err == nil || errors.Is(err, registry.ErrUnpublished) {
				t.Errorf("CurrentVMImage() = %+v, %v, want the revision turned away", img, err)
			}
		})
	}
}

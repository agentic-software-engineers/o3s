package registry_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"testing"

	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/v1/remote"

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
	ref, err := name.ParseReference(r.Host + "/" + vmRepo + ":" + fixture.Version + "-" + vmArch)
	// Stop when the tag fails to parse
	if err != nil {
		t.Fatalf("ParseReference() = %v", err)
	}
	// Require the digest of the manifest the tag names, which the revision's attestation names
	if d, err := remote.Head(ref); err != nil || img.Digest != d.Digest.Hex {
		t.Errorf("CurrentVMImage() names the manifest %s, want %v, %v", img.Digest, d, err)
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

// mark is the body of an urgent mark for the release and architecture the tests ask about.
func mark(version, arch string, since int, reason string) string {
	body, _ := json.Marshal(map[string]any{"version": version, "arch": arch, "since": since, "reason": reason})
	return string(body)
}

// A release's urgent mark yields the first revision that carries the fix and what it mends, and a release without a
// mark marks nothing urgent.
func TestVMUrgencyOfReadsTheMark(t *testing.T) {
	r := aRegistry(t)
	// Stop when the mark fails to publish
	if err := r.PushVMUrgency(vmRepo, fixture.Version+"-"+vmArch+"-urgent", mark(fixture.Version, vmArch, 2, fixture.Reason)); err != nil {
		t.Fatalf("Setup: PushVMUrgency() = %v", err)
	}

	ref, err := name.ParseReference(r.Host + "/" + vmRepo + ":" + fixture.Version + "-" + vmArch + "-urgent")
	// Stop when the mark's tag fails to parse
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	held, err := remote.Head(ref)
	// Stop when the mark's manifest stays unknown
	if err != nil {
		t.Fatalf("Setup: remote.Head() = %v", err)
	}

	marked, err := registry.VMUrgencyOf(t.Context(), r.Host+"/"+vmRepo, fixture.Version, vmArch)
	unmarked, unmarkedErr := registry.VMUrgencyOf(t.Context(), r.Host+"/"+vmRepo, fixture.NewerVersion, vmArch)

	// Require the mark as written, with the digest of the manifest that holds it
	if want := (registry.VMUrgency{Since: 2, Reason: fixture.Reason, Digest: held.Digest.Hex}); err != nil || marked != want {
		t.Errorf("VMUrgencyOf(marked) = %+v, %v, want %+v", marked, err, want)
	}
	// Require nothing urgent for a release without a mark
	if unmarkedErr != nil || unmarked != (registry.VMUrgency{}) {
		t.Errorf("VMUrgencyOf(unmarked) = %+v, %v, want nothing urgent", unmarked, unmarkedErr)
	}
}

// A mark that names another architecture, no revision, or a reason other than one printable line is turned away, so a
// mark moved to another tag, or one the terminal would show otherwise than written, asks nobody to restart.
func TestVMUrgencyOfTurnsAwayAMarkThatNamesOtherwise(t *testing.T) {
	tests := map[string]string{
		"another architecture": mark(fixture.Version, "arm64", 2, fixture.Reason),
		"another release":      mark(fixture.NewerVersion, vmArch, 2, fixture.Reason),
		"no revision":          mark(fixture.Version, vmArch, 0, fixture.Reason),
		"two lines":            mark(fixture.Version, vmArch, 2, fixture.Reason+"\n"+fixture.Reason),
		"a control character":  mark(fixture.Version, vmArch, 2, fixture.Reason+"\x1b[2J"),
	}
	// Check every mark that names otherwise
	for name, body := range tests {
		t.Run(name, func(t *testing.T) {
			r := aRegistry(t)
			// Stop when the mark fails to publish
			if err := r.PushVMUrgency(vmRepo, fixture.Version+"-"+vmArch+"-urgent", body); err != nil {
				t.Fatalf("Setup: PushVMUrgency() = %v", err)
			}

			got, err := registry.VMUrgencyOf(t.Context(), r.Host+"/"+vmRepo, fixture.Version, vmArch)

			// Require the mark turned away
			if err == nil {
				t.Errorf("VMUrgencyOf() = %+v, want the mark turned away", got)
			}
		})
	}
}

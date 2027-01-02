//go:build linux || darwin || windows

package vm

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/attest"
	"github.com/agentic-software-engineers/o3s/internal/fetch"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/registry"
	"github.com/agentic-software-engineers/o3s/internal/registry/registrytest"
	"github.com/agentic-software-engineers/o3s/internal/release"
)

// A VM takes an image by its checksum, and counts revisions within one release alone: a later release's first revision
// wins over any revision of an earlier one, an earlier revision of the same release is turned away, and a rejected
// revision stays refused while a later one is taken.
func TestWantsCountsRevisionsWithinARelease(t *testing.T) {
	booted := func(revision int) Base {
		return Base{Sum: fixture.ImageSum, Version: fixture.Version, Revision: revision}
	}
	cases := []struct {
		name    string
		machine Machine
		image   Base
		want    bool
		err     error
	}{
		{"a later release's first revision", Machine{Image: booted(7)}, Base{Sum: fixture.NewerImageSum, Version: fixture.NewerVersion, Revision: 1}, true, nil},
		{"the rejected revision", Machine{Image: booted(2), Rejected: Base{Sum: fixture.NewerImageSum, Version: fixture.Version, Revision: 3}}, Base{Sum: fixture.NewerImageSum, Version: fixture.Version, Revision: 3}, false, ErrRejected},
		{"a revision after the rejected one", Machine{Image: booted(2), Rejected: Base{Sum: fixture.NewerImageSum, Version: fixture.Version, Revision: 3}}, Base{Sum: fixture.LatestImageSum, Version: fixture.Version, Revision: 4}, true, nil},
		{"an earlier revision than the booted one", Machine{Image: booted(3)}, Base{Sum: fixture.NewerImageSum, Version: fixture.Version, Revision: 2}, false, ErrEarlierRevision},
		{"an earlier revision than the staged one", Machine{Image: booted(1), Staged: Base{Sum: fixture.NewerImageSum, Version: fixture.Version, Revision: 3}}, Base{Sum: fixture.LatestImageSum, Version: fixture.Version, Revision: 2}, false, ErrEarlierRevision},
		{"another image of a VM whose record names no revision", Machine{Image: Base{Sum: fixture.ImageSum}}, Base{Sum: fixture.NewerImageSum, Version: fixture.Version, Revision: 1}, true, nil},
		{"the same image of a VM whose record names no revision", Machine{Image: Base{Sum: fixture.ImageSum}}, Base{Sum: fixture.ImageSum, Version: fixture.Version, Revision: 1}, false, nil},
		{"any image of a VM made before its record named its image", Machine{}, Base{Sum: fixture.ImageSum, Version: fixture.Version, Revision: 1}, true, nil},
	}
	// Offer each VM its image
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := wants(c.machine, c.image)

			// Require the case's answer
			if got != c.want || !errors.Is(err, c.err) {
				t.Errorf("wants() = %v, %v, want %v, %v", got, err, c.want, c.err)
			}
		})
	}
}

// aRelease runs the test as the release of fixture.Version, with the registry's repository of VM images at a fresh
// in-memory registry, which it hands back.
func aRelease(t *testing.T) *registrytest.Registry {
	t.Helper()
	t.Setenv(imageSetting, "")
	before, repo := release.Version, imageRepo
	release.Version = fixture.Version
	r, err := registrytest.New()
	// Stop when the registry fails to come up
	if err != nil {
		t.Fatalf("Setup: registrytest.New() = %v", err)
	}
	imageRepo = r.Host + "/o3s-vm"
	verified := verifyImage
	verifyImage = func(context.Context, string, attest.Signer) error { return nil }
	t.Cleanup(func() { release.Version, imageRepo, verifyImage = before, repo, verified; r.Close() })
	return r
}

// An update takes the revision the registry's tag for the running release names, with its release and number, and
// saves the image the registry holds.
func TestCurrentImageTakesTheRegistrysRevision(t *testing.T) {
	r := aRelease(t)
	file := "o3s-vm-" + runtime.GOARCH + ".raw.zst"
	// Stop when the revision fails to publish
	if err := r.PushVMImage("o3s-vm", fixture.Version+"-"+runtime.GOARCH, fixture.Version, "3", file, []byte(fixture.PackedImage)); err != nil {
		t.Fatalf("Setup: PushVMImage() = %v", err)
	}
	sum := sha256.Sum256([]byte(fixture.PackedImage))
	want := Base{Sum: hex.EncodeToString(sum[:]), Version: fixture.Version, Revision: 3}

	s, err := currentImage(t.Context())

	// Require the revision the tag names
	if err != nil || s.base != want {
		t.Fatalf("currentImage() = %+v, %v, want %+v", s.base, err, want)
	}
	dst := filepath.Join(t.TempDir(), file)
	// Require the image the registry holds
	if err := s.save(t.Context(), dst); err != nil {
		t.Fatalf("save() = %v", err)
	}
	// Require the saved image to hold the registry's bytes
	if got, err := os.ReadFile(dst); err != nil || string(got) != fixture.PackedImage {
		t.Errorf("save() writes %q, %v, want %q", got, err, fixture.PackedImage)
	}
}

// A revision is saved only once its build provenance verifies, signed at the release's tag for the first revision and
// on main for every later one, and one that fails to verify is never saved.
func TestARevisionSavesOnlyOnceItsSignerVerifies(t *testing.T) {
	cases := []struct {
		name     string
		revision string
		ref      string
		err      error
	}{
		{"the first revision", "1", "refs/tags/v" + fixture.Version, nil},
		{"a nightly revision", "3", "refs/heads/main", nil},
		{"a revision without its attestation", "3", "refs/heads/main", attest.ErrUnverified},
	}
	// Save each revision
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := aRelease(t)
			file := "o3s-vm-" + runtime.GOARCH + ".raw.zst"
			// Stop when the revision fails to publish
			if err := r.PushVMImage("o3s-vm", fixture.Version+"-"+runtime.GOARCH, fixture.Version, c.revision, file, []byte(fixture.PackedImage)); err != nil {
				t.Fatalf("Setup: PushVMImage() = %v", err)
			}
			var asked attest.Signer
			verifyImage = func(_ context.Context, _ string, s attest.Signer) error {
				asked = s
				return c.err
			}
			s, err := currentImage(t.Context())
			// Stop when the revision fails to read
			if err != nil {
				t.Fatalf("Setup: currentImage() = %v", err)
			}
			dst := filepath.Join(t.TempDir(), file)

			err = s.save(t.Context(), dst)

			_, saved := os.Stat(dst)
			// Require the signer at the revision's ref, and the image saved only where it verifies
			if !errors.Is(err, c.err) || (c.err == nil) != (err == nil) || asked.Ref != c.ref || asked.Workflow != "vm-image-release.yaml" || (saved == nil) != (c.err == nil) {
				t.Errorf("save() = %v, asked %s, saved %v, want %v from %s", err, asked, saved == nil, c.err, c.ref)
			}
		})
	}
}

// A release whose tag the registry lacks yet reads as unpublished, and an update takes no image from elsewhere.
func TestCurrentImageTellsAnUnpublishedReleaseApart(t *testing.T) {
	aRelease(t)

	s, err := currentImage(t.Context())

	// Require the release to read as unpublished
	if !errors.Is(err, registry.ErrUnpublished) {
		t.Errorf("currentImage() = %+v, %v, want %v", s.base, err, registry.ErrUnpublished)
	}
}

// A new VM starts from the image its release attaches and records it as the release's first revision, while an image
// the environment names records its checksum alone.
func TestReleaseImageRecordsTheReleasesFirstRevision(t *testing.T) {
	aRelease(t)
	dir := t.TempDir()
	image := filepath.Join(dir, release.Current().ImageAsset())
	// Stop when the release's checksum fails to write
	if err := os.WriteFile(image+".sha256", []byte(fixture.ImageSum+"  base.raw.zst\n"), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Setenv("O3S_RELEASE_URL", fetch.FileURL(dir))

	attached, err := releaseImage(t.Context())
	t.Setenv(imageSetting, image)
	named, namedErr := releaseImage(t.Context())

	// Require the release's first revision for the attached image
	if want := (Base{Sum: fixture.ImageSum, Version: fixture.Version, Revision: 1}); err != nil || attached.base != want {
		t.Errorf("releaseImage() = %+v, %v, want %+v", attached.base, err, want)
	}
	// Require the checksum alone for the named image
	if want := (Base{Sum: fixture.ImageSum}); namedErr != nil || named.base != want {
		t.Errorf("releaseImage() with %s = %+v, %v, want %+v", imageSetting, named.base, namedErr, want)
	}
}

// A VM counts as urgent to restart only where its release marks a revision the current image reaches, and the VM boots
// an image below it: an earlier revision of the release, whether a later one than the VM's is current already, an
// earlier release, or one whose release stays unknown. A release without a mark, and a VM on the current image, count
// as nothing urgent.
func TestUrgentCountsAnImageBelowTheMarkedRevision(t *testing.T) {
	revision := func(sum string, n int) Base { return Base{Sum: sum, Version: fixture.NewerVersion, Revision: n} }
	current := revision(fixture.LatestImageSum, 3)
	marked := registry.VMUrgency{Since: 2, Reason: fixture.Reason}
	cases := []struct {
		name   string
		booted Base
		mark   registry.VMUrgency
		want   bool
	}{
		{"an earlier revision than the marked one, a later one current", revision(fixture.ImageSum, 1), marked, true},
		{"the marked revision", revision(fixture.NewerImageSum, 2), marked, false},
		{"the current image", current, marked, false},
		{"an earlier release", Base{Sum: fixture.ImageSum, Version: fixture.Version, Revision: 4}, marked, true},
		{"an image whose release stays unknown", Base{Sum: fixture.ImageSum}, marked, true},
		{"a release without a mark", revision(fixture.ImageSum, 1), registry.VMUrgency{}, false},
		{"an earlier release, no mark", Base{Sum: fixture.ImageSum, Version: fixture.Version, Revision: 1}, registry.VMUrgency{}, false},
		{"a mark the current image stays below", revision(fixture.ImageSum, 1), registry.VMUrgency{Since: 4, Reason: fixture.Reason}, false},
	}
	// Judge each VM's image against the mark
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// Require the case's answer
			if got := urgent(c.booted, current, c.mark); got != c.want {
				t.Errorf("urgent(%+v, %+v, %+v) = %v, want %v", c.booted, current, c.mark, got, c.want)
			}
		})
	}
}

// A VM that boots an earlier revision than the marked one hears what the fix mends while the current image waits staged,
// asked again at every update until it boots it, and hears the fix unapplied where the image failed to come up on it
// before. A VM with the image still to stage, one on the current image, and one whose mark fails to verify hear of no
// fix, the last with the failure, and a staged image waits whether it brings one or not.
func TestWaitingNamesTheFixWhileTheVMBootsBelowIt(t *testing.T) {
	r := aRelease(t)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	file := "o3s-vm-" + runtime.GOARCH + ".raw.zst"
	// Stop when the current revision fails to publish
	if err := r.PushVMImage("o3s-vm", fixture.Version+"-"+runtime.GOARCH, fixture.Version, "3", file, []byte(fixture.PackedImage)); err != nil {
		t.Fatalf("Setup: PushVMImage() = %v", err)
	}
	body := `{"version":"` + fixture.Version + `","arch":"` + runtime.GOARCH + `","since":2,"reason":"` + fixture.Reason + `"}`
	// Stop when the mark fails to publish
	if err := r.PushVMUrgency("o3s-vm", fixture.Version+"-"+runtime.GOARCH+"-urgent", body); err != nil {
		t.Fatalf("Setup: PushVMUrgency() = %v", err)
	}
	sum := sha256.Sum256([]byte(fixture.PackedImage))
	current := Base{Sum: hex.EncodeToString(sum[:]), Version: fixture.Version, Revision: 3}
	below := Base{Sum: fixture.ImageSum, Version: fixture.Version, Revision: 1}
	cases := []struct {
		name    string
		machine Machine
		verify  error
		want    Waiting
		wantErr error
	}{
		{"below the mark, the current image staged", Machine{Image: below, Staged: current}, nil, Waiting{Staged: true, Urgent: fixture.Reason}, nil},
		{"below the mark, the current image rejected", Machine{Image: below, Rejected: current}, nil, Waiting{Urgent: fixture.Reason}, ErrRejected},
		{"below the mark, the current image still to stage", Machine{Image: below}, nil, Waiting{}, nil},
		{"below the mark, the mark unsigned or signed by another", Machine{Image: below, Staged: current}, attest.ErrUnverified, Waiting{Staged: true}, ErrUnattested},
		{"below the mark, the mark's attestation unchecked", Machine{Image: below, Staged: current}, attest.ErrUnchecked, Waiting{Staged: true}, attest.ErrUnchecked},
		{"on the current image, an earlier one staged", Machine{Image: current, Staged: below}, nil, Waiting{Staged: true}, nil},
		{"on the current image", Machine{Image: current}, nil, Waiting{}, nil},
	}
	// Ask about each VM
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := vmDir(fixture.VMName)
			// Stop when the VM's folder fails to make
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatalf("Setup: %v", err)
			}
			c.machine.Name = fixture.VMName
			keepMachine(t, dir, c.machine)
			// Stage the disk where the case has one staged
			if c.machine.Staged != (Base{}) {
				// Stop when the staged disk fails to write
				if err := os.WriteFile(rootsIn(dir, testRoot).staged, nil, 0o600); err != nil {
					t.Fatalf("Setup: %v", err)
				}
			}

			var asked attest.Signer
			verifyImage = func(_ context.Context, _ string, s attest.Signer) error {
				asked = s
				return c.verify
			}

			got, err := waiting(t.Context(), fixture.VMName, testRoot)

			// Require the fix named where the VM boots below it, unapplied where it turned the image away
			if !errors.Is(err, c.wantErr) || got != c.want {
				t.Errorf("waiting() = %+v, %v, want %+v, %v", got, err, c.want, c.wantErr)
			}
			// Require the mark held to the workflow that marks by hand on main
			if asked != (attest.Signer{}) && asked != urgencySigner {
				t.Errorf("waiting() asked %s, want %s", asked, urgencySigner)
			}
		})
	}
}

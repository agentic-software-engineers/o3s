//go:build linux || darwin || windows

package vm

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"runtime"

	"github.com/agentic-software-engineers/o3s/internal/attest"
	"github.com/agentic-software-engineers/o3s/internal/fetch"
	"github.com/agentic-software-engineers/o3s/internal/registry"
	"github.com/agentic-software-engineers/o3s/internal/release"
)

// imageRepo is the repository in the registry that holds every revision of the releases' VM images.
var imageRepo = release.VMImage

// verifyImage checks a revision's build provenance before an update saves it.
var verifyImage = attest.Verify

// imageSigner is the workflow run that signs a revision of a release's VM image: the release's tag for its first
// revision, and main for the nightly revisions after it. A binary checks the revisions of its own release alone, and
// every release from the first that carries the check on signs them with this workflow.
func imageSigner(version string, revision int) attest.Signer {
	s := attest.Signer{Repo: release.Repo, Workflow: "vm-image-release.yaml", Ref: "refs/heads/main"}
	// Take the release's tag for its first revision
	if revision == 1 {
		s.Ref = "refs/tags/v" + version
	}
	return s
}

// urgencySigner is the workflow run that signs a release's urgent mark, one run by hand on main.
var urgencySigner = attest.Signer{Repo: release.Repo, Workflow: "vm-image-urgent.yaml", Ref: "refs/heads/main"}

// source is a base image a VM's disk can start from, and how to save it, packed and checked, to a file.
type source struct {
	base Base
	save func(ctx context.Context, dst string) error
}

// releaseImage is the image a new VM starts from: the file the environment names, else the image the running release
// attaches, which is the release's first revision.
func releaseImage(ctx context.Context) (source, error) {
	url, err := imageURL()
	// Hand back an image that stays unnamed
	if err != nil {
		return source{}, err
	}
	sum, err := fetch.Checksum(ctx, url+".sha256")
	// Hand back an image whose checksum is out of reach
	if err != nil {
		return source{}, err
	}
	b := Base{Sum: sum}
	version := release.Running()
	// Name the release and its first revision, where the image is a release's own
	if os.Getenv(imageSetting) == "" && release.IsRelease(version) {
		b.Version, b.Revision = version, 1
	}
	return source{base: b, save: func(ctx context.Context, dst string) error {
		return fetch.File(ctx, url, sum, dst)
	}}, nil
}

// currentImage is the image an update moves a VM to: the file the environment names, or the image of a build outside
// every release, else the revision the registry's tag for the running release names, whose save checks its build
// provenance first. A release whose tag the registry lacks hands back registry.ErrUnpublished.
func currentImage(ctx context.Context) (source, error) {
	version := release.Running()
	// Take the release's image where no registry holds revisions of it
	if os.Getenv(imageSetting) != "" || !release.IsRelease(version) {
		return releaseImage(ctx)
	}
	img, err := registry.CurrentVMImage(ctx, imageRepo, version, runtime.GOARCH)
	// Hand back a revision out of reach
	if err != nil {
		return source{}, err
	}
	return source{base: Base{Sum: img.Sum, Version: img.Version, Revision: img.Revision}, save: func(ctx context.Context, dst string) error {
		// Turn away a revision its signer never attested, or one whose attestation stays unchecked
		if err := verifyImage(ctx, img.Sum, imageSigner(img.Version, img.Revision)); err != nil {
			return fmt.Errorf("%s: %w", imageRepo+"@sha256:"+img.Sum, err)
		}
		body, err := img.Open()
		// Hand back an image that fails to open
		if err != nil {
			return err
		}
		defer body.Close()
		return fetch.Save(body, imageRepo+"@sha256:"+img.Sum, img.Sum, dst)
	}}, nil
}

// waiting reads what a VM, whose root disk is the file named, holds staged for its next start: whether a new image
// waits, and what urgent fix of the running release's current image it brings, where the VM boots an image below the
// first revision that carries the fix and has the current image staged, and the mark's attestation verifies. It names
// the fix with ErrRejected where the current image failed to come up on the VM before, and names none for an image
// still to stage, one the environment names, a build outside every release, or a mark that fails to verify, the last
// with the failure.
func waiting(ctx context.Context, name, file string) (Waiting, error) {
	dir := vmDir(name)
	m, err := machineOf(dir, rootsIn(dir, file))
	// Turn away a VM yet to be created
	if errors.Is(err, fs.ErrNotExist) {
		return Waiting{}, fmt.Errorf("%w: %s", ErrAbsent, name)
	}
	// Hand back a machine that fails to read
	if err != nil {
		return Waiting{}, err
	}
	w := Waiting{Staged: m.Staged.Sum != ""}
	s, err := currentImage(ctx)
	// Hand back an image out of reach, and leave an image outside the registry's revisions unmarked
	if err != nil || s.base.Version == "" || s.base.Revision == 0 {
		return w, err
	}
	u, err := registry.VMUrgencyOf(ctx, imageRepo, s.base.Version, runtime.GOARCH)
	// Hand back a mark out of reach
	if err != nil {
		return w, err
	}
	// Name no fix for a VM that boots an image with it, or one that lacks it and has the current image still to stage
	if !urgent(m.Image, s.base, u) || m.Staged.Sum != s.base.Sum && m.Rejected.Sum != s.base.Sum {
		return w, nil
	}
	err = verifyImage(ctx, u.Digest, urgencySigner)
	// Name no fix for a mark its signer never attested, or one whose attestation stays unchecked
	switch {
	case errors.Is(err, attest.ErrUnverified):
		return w, fmt.Errorf("%w: %w", ErrUnattested, err)
	case err != nil:
		return w, fmt.Errorf("the urgent mark %s: %w", imageRepo, err)
	}
	// Name the fix the VM stays without, where the current image failed to come up on it before
	if m.Staged.Sum != s.base.Sum {
		return Waiting{Staged: w.Staged, Urgent: u.Reason}, ErrRejected
	}
	return Waiting{Staged: true, Urgent: u.Reason}, nil
}

// urgent reports whether a VM that boots an image lacks an urgent fix the current image carries: the release marks a
// revision the current image reaches, and the VM boots another image, one whose release stays unknown, of an earlier
// release, or an earlier revision of the same release than the marked one.
func urgent(booted, current Base, u registry.VMUrgency) bool {
	switch {
	// Leave a release without a mark, a mark the current image stays below, and a VM that boots the current image
	case u.Since == 0 || current.Revision < u.Since || booted.Sum == current.Sum:
		return false
	// Take an image whose release stays unknown as one below the fix
	case booted.Version == "":
		return true
	// Compare revisions within one release alone
	case booted.Version == current.Version:
		return booted.Revision < u.Since
	}
	return release.Newer(current.Version, booted.Version)
}

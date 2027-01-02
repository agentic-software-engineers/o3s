//go:build linux || darwin || windows

package vm

import (
	"context"
	"fmt"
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

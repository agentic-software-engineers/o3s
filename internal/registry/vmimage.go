package registry

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/remote"
)

// The annotations a revision of a release's VM image names its release and its number by.
const (
	versionAnnotation  = "org.opencontainers.image.version"
	revisionAnnotation = "io.o3s.vm.revision"
	titleAnnotation    = "org.opencontainers.image.title"
)

// ErrUnpublished marks a release whose VM image the registry holds no tag for yet, as before the release's smoke test
// passes.
var ErrUnpublished = errors.New("holds no published VM image yet")

// VMImage is a revision of a release's VM image, as the tag homes follow names it.
type VMImage struct {
	// Sum is the SHA-256 checksum of the packed image, the digest of the layer that holds it.
	Sum string
	// Version is the release the image carries, and Revision its number among the release's images.
	Version  string
	Revision int
	// layer holds the packed image.
	layer v1.Layer
}

// Open reads the packed image from the registry, checked against its digest as it reads.
func (i VMImage) Open() (io.ReadCloser, error) {
	return i.layer.Compressed()
}

// CurrentVMImage reads the revision of a release's VM image for an architecture that the tag <version>-<arch> names in a
// repository, whose file is o3s-vm-<arch>.raw.zst. It turns away a revision that names another release.
func CurrentVMImage(ctx context.Context, repo, version, arch string) (VMImage, error) {
	ref, err := name.ParseReference(repo + ":" + version + "-" + arch)
	// Hand back a tag that fails to parse
	if err != nil {
		return VMImage{}, err
	}
	// Read the public image without a login, which a stale one of the user's could only turn away
	img, err := remote.Image(ref, remote.WithContext(ctx), remote.WithAuth(authn.Anonymous))
	// Hand back why the registry fails to serve the tag
	if err != nil {
		return VMImage{}, served(ref.Context().RegistryStr(), err, fmt.Errorf("%s %w for %s", repo, ErrUnpublished, version))
	}
	m, err := img.Manifest()
	// Hand back a manifest that fails to read
	if err != nil {
		return VMImage{}, err
	}
	// Turn away a revision of another release
	if got := m.Annotations[versionAnnotation]; got != version {
		return VMImage{}, fmt.Errorf("%s names release %q, want %q", ref, got, version)
	}
	revision, err := strconv.Atoi(m.Annotations[revisionAnnotation])
	// Turn away a revision without its number
	if err != nil || revision < 1 {
		return VMImage{}, fmt.Errorf("%s names no revision", ref)
	}
	file := "o3s-vm-" + arch + ".raw.zst"
	// Take the layer that holds the packed image
	for _, l := range m.Layers {
		// Look further while the layer holds another file, or one named by a digest other than SHA-256
		if l.Annotations[titleAnnotation] != file || l.Digest.Algorithm != "sha256" {
			continue
		}
		layer, err := img.LayerByDigest(l.Digest)
		return VMImage{Sum: l.Digest.Hex, Version: version, Revision: revision, layer: layer}, err
	}
	return VMImage{}, fmt.Errorf("%s holds no %s", ref, file)
}

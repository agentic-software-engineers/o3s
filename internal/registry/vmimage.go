package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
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

// ErrUnpublished marks a release whose VM image the registry holds no tag for yet, as while the release is still
// publishing.
var ErrUnpublished = errors.New("holds no published VM image yet")

// VMImage is a revision of a release's VM image, as the tag homes follow names it.
type VMImage struct {
	// Digest is the SHA-256 digest of the manifest that holds the revision, which its attestation names.
	Digest string
	// Sum is the SHA-256 checksum of the packed image, the digest of the layer the manifest holds it in.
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
	digest, err := img.Digest()
	// Hand back a manifest whose digest fails to compute
	if err != nil {
		return VMImage{}, err
	}
	file := "o3s-vm-" + arch + ".raw.zst"
	// Take the layer that holds the packed image
	for _, l := range m.Layers {
		// Look further while the layer holds another file, or one named by a digest other than SHA-256
		if l.Annotations[titleAnnotation] != file || l.Digest.Algorithm != "sha256" {
			continue
		}
		layer, err := img.LayerByDigest(l.Digest)
		return VMImage{Digest: digest.Hex, Sum: l.Digest.Hex, Version: version, Revision: revision, layer: layer}, err
	}
	return VMImage{}, fmt.Errorf("%s holds no %s", ref, file)
}

// urgentFile is the file a release's urgent mark holds.
const urgentFile = "urgent.json"

// reasonForm is the form of an urgent mark's reason: one line of printable characters, as a terminal shows it.
var reasonForm = regexp.MustCompile(`^[[:print:]]{1,200}$`)

// VMUrgency is a release's urgent mark for its VM image: the first revision that carries an urgent fix, what the fix
// mends, and the SHA-256 digest of the manifest that holds the mark, which its attestation names. A zero Since marks
// nothing urgent.
type VMUrgency struct {
	Since  int
	Reason string
	Digest string
}

// VMUrgencyOf reads the urgent mark of a release's VM image for an architecture that the tag
// <version>-<arch>-urgent names in a repository, and marks nothing urgent where the tag is missing. It turns away a
// mark that names another release or architecture, no revision, or a reason other than one printable line.
func VMUrgencyOf(ctx context.Context, repo, version, arch string) (VMUrgency, error) {
	ref, err := name.ParseReference(repo + ":" + version + "-" + arch + "-urgent")
	// Hand back a tag that fails to parse
	if err != nil {
		return VMUrgency{}, err
	}
	// Read the public mark without a login, which a stale one of the user's could only turn away
	img, err := remote.Image(ref, remote.WithContext(ctx), remote.WithAuth(authn.Anonymous))
	// Mark nothing urgent where the release holds no mark, and hand back why the registry fails otherwise
	if err != nil {
		err = served(ref.Context().RegistryStr(), err, ErrUnpublished)
		if errors.Is(err, ErrUnpublished) {
			return VMUrgency{}, nil
		}
		return VMUrgency{}, err
	}
	m, err := img.Manifest()
	// Hand back a manifest that fails to read
	if err != nil {
		return VMUrgency{}, err
	}
	digest, err := img.Digest()
	// Hand back a manifest whose digest fails to compute
	if err != nil {
		return VMUrgency{}, err
	}
	// Take the layer that holds the mark
	for _, l := range m.Layers {
		// Look further while the layer holds another file
		if l.Annotations[titleAnnotation] != urgentFile {
			continue
		}
		layer, err := img.LayerByDigest(l.Digest)
		// Hand back a layer that fails to name
		if err != nil {
			return VMUrgency{}, err
		}
		u, err := readUrgency(ref.String(), layer, version, arch)
		u.Digest = digest.Hex
		return u, err
	}
	return VMUrgency{}, fmt.Errorf("%s holds no %s", ref, urgentFile)
}

// readUrgency reads an urgent mark from the layer that holds it, and turns away one that names another release or
// architecture, no revision, or a reason other than one printable line.
func readUrgency(ref string, layer v1.Layer, version, arch string) (VMUrgency, error) {
	rc, err := layer.Compressed()
	// Hand back a mark that fails to open
	if err != nil {
		return VMUrgency{}, err
	}
	defer rc.Close()
	var mark struct {
		Version, Arch, Reason string
		Since                 int
	}
	// Hand back a mark that fails to decode
	if err := json.NewDecoder(io.LimitReader(rc, 4096)).Decode(&mark); err != nil {
		return VMUrgency{}, fmt.Errorf("%s: %w", ref, err)
	}
	switch {
	// Turn away a mark of another image
	case mark.Version != version || mark.Arch != arch:
		return VMUrgency{}, fmt.Errorf("%s marks %s-%s, want %s-%s", ref, mark.Version, mark.Arch, version, arch)
	// Turn away a mark without its revision
	case mark.Since < 1:
		return VMUrgency{}, fmt.Errorf("%s names no revision", ref)
	// Turn away a reason a terminal would show otherwise than written
	case !reasonForm.MatchString(mark.Reason):
		return VMUrgency{}, fmt.Errorf("%s names a reason other than one printable line", ref)
	}
	return VMUrgency{Since: mark.Since, Reason: mark.Reason}, nil
}

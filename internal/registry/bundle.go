package registry

import (
	"context"
	"io"
	"strings"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/v1/remote"
)

// bundleType is what the artifact type of every version of a Sigstore bundle starts with.
const bundleType = "application/vnd.dev.sigstore.bundle"

// maxBundle bounds the bytes read of one Sigstore bundle.
const maxBundle = 1 << 20

// Bundles reads the Sigstore bundles a repository holds beside the manifest with the SHA-256 digest given, each the
// first layer of an artifact that refers to the manifest. A manifest no bundle refers to has none.
func Bundles(ctx context.Context, repo, digest string) ([][]byte, error) {
	ref, err := name.NewDigest(repo + "@sha256:" + digest)
	// Hand back a digest that fails to parse
	if err != nil {
		return nil, err
	}
	// Read the public bundles without a login, which a stale one of the user's could only turn away
	opts := []remote.Option{remote.WithContext(ctx), remote.WithAuth(authn.Anonymous)}
	index, err := remote.Referrers(ref, opts...)
	// Hand back why the registry fails to name what refers to the manifest
	if err != nil {
		return nil, served(ref.Context().RegistryStr(), err, err)
	}
	m, err := index.IndexManifest()
	// Hand back a list that fails to read
	if err != nil {
		return nil, err
	}
	var bundles [][]byte
	// Read every bundle among what refers to the manifest
	for _, d := range m.Manifests {
		// Leave out an artifact of another type
		if !strings.HasPrefix(d.ArtifactType, bundleType) {
			continue
		}
		b, err := firstLayer(ref.Context().Digest(d.Digest.String()), opts)
		// Hand back why the registry fails to serve the bundle
		if err != nil {
			return nil, served(ref.Context().RegistryStr(), err, err)
		}
		bundles = append(bundles, b)
	}
	return bundles, nil
}

// firstLayer reads the first layer of an artifact, up to maxBundle bytes, and nothing of an artifact without layers.
func firstLayer(ref name.Digest, opts []remote.Option) ([]byte, error) {
	img, err := remote.Image(ref, opts...)
	// Hand back an artifact out of reach
	if err != nil {
		return nil, err
	}
	layers, err := img.Layers()
	// Hand back layers that fail to read, and nothing where the artifact holds none
	if err != nil || len(layers) == 0 {
		return nil, err
	}
	rc, err := layers[0].Compressed()
	// Hand back a layer that fails to open
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, maxBundle))
}

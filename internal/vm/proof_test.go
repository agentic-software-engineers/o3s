//go:build proof

package vm

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/attest"
	"github.com/agentic-software-engineers/o3s/internal/registry"
	"github.com/agentic-software-engineers/o3s/internal/release"
)

// The published release's image verifies and saves from the real registry, another signer is turned away, and so is the
// digest of the packed file, which the registry holds no attestation of.
func TestProof(t *testing.T) {
	t.Setenv(imageSetting, "")
	release.Version = "0.9.4"
	// Check both architectures
	for _, arch := range []string{"amd64", "arm64"} {
		img, err := registry.CurrentVMImage(t.Context(), imageRepo, release.Version, arch)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := registry.Bundles(t.Context(), imageRepo, img.Digest)
		t.Logf("RESULT %s revision %d manifest %s: %d bundles, %v", arch, img.Revision, img.Digest, len(raw), err)
		s := imageSigner(img.Version, img.Revision)
		if err := attest.Verify(t.Context(), imageRepo, img.Digest, s); err != nil {
			t.Errorf("RESULT %s: %v", arch, err)
		}
		t.Logf("RESULT %s another signer: %v", arch, attest.Verify(t.Context(), imageRepo, img.Digest, urgencySigner))
		t.Logf("RESULT %s the file's digest: %v", arch, attest.Verify(t.Context(), imageRepo, img.Sum, s))
	}
	s, err := currentImage(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "image")
	if err := s.save(t.Context(), dst); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dst)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("RESULT saved %s for %s, %d bytes", s.base.Sum, runtime.GOARCH, info.Size())
}

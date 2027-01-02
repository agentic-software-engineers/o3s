package attest

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sigstore/sigstore-go/pkg/bundle"
	"github.com/sigstore/sigstore-go/pkg/root"

	"github.com/agentic-software-engineers/o3s/internal/registry"
	"github.com/agentic-software-engineers/o3s/internal/registry/registrytest"
)

// The attestation in testdata is a release's own: the build provenance of a VM image that a release workflow signed at
// the release's tag, as GitHub's attestation store handed it out, beside Sigstore's public-good trusted root of the
// time, so the checks run without a network. Its signer is the one that release used, so these tests hold check to
// whatever signer it is given; which signers a VM image needs, vm's tests hold.
const (
	// subject is the SHA-256 digest of the image the attestation names.
	subject = "211209cb3a2301ec73026f90704b7ae0d33653d4ead073aae008261bfb56f492"
	// otherSubject is a digest the attestation names nowhere.
	otherSubject = "0000000000000000000000000000000000000000000000000000000000000000"
)

// signer is the workflow run that signed the attestation in testdata.
var signer = Signer{Repo: "agentic-software-engineers/o3s", Workflow: "publish.yaml", Ref: "refs/tags/v0.9.3-rc.1"}

// fixtures reads the trusted root and the attestation in testdata.
func fixtures(t *testing.T) (root.TrustedMaterial, *bundle.Bundle) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "trusted_root.json"))
	// Stop when the trusted root fails to read
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	tm, err := root.NewTrustedRootFromJSON(data)
	// Stop when the trusted root fails to parse
	if err != nil {
		t.Fatalf("Setup: NewTrustedRootFromJSON() = %v", err)
	}
	b, err := bundle.LoadJSONFromPath(filepath.Join("testdata", "bundle.json"))
	// Stop when the attestation fails to read
	if err != nil {
		t.Fatalf("Setup: LoadJSONFromPath() = %v", err)
	}
	return tm, b
}

// The attestation verifies for its own subject and signer, and for no other subject, workflow, ref or repository.
func TestCheckHoldsTheSignerToItsWorkflowRefAndRepository(t *testing.T) {
	tm, b := fixtures(t)
	cases := []struct {
		name   string
		digest string
		signer Signer
		want   error
	}{
		{"its own subject and signer", subject, signer, nil},
		{"another subject", otherSubject, signer, ErrUnverified},
		{"another workflow", subject, Signer{Repo: signer.Repo, Workflow: "vm-image-release.yaml", Ref: signer.Ref}, ErrUnverified},
		{"another ref", subject, Signer{Repo: signer.Repo, Workflow: signer.Workflow, Ref: "refs/heads/main"}, ErrUnverified},
		{"another repository", subject, Signer{Repo: "agentic-software-engineers/other", Workflow: signer.Workflow, Ref: signer.Ref}, ErrUnverified},
	}
	// Check the attestation against each case
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := check(tm, []*bundle.Bundle{b}, c.digest, c.signer)

			// Require the case's outcome
			if !errors.Is(err, c.want) || (c.want == nil) != (err == nil) {
				t.Errorf("check() = %v, want %v", err, c.want)
			}
		})
	}
}

// An attestation whose certificate names another issuer than GitHub Actions, or whose statement is of another type
// than build provenance, counts as none.
func TestCheckHoldsTheIssuerAndTheStatementType(t *testing.T) {
	tm, b := fixtures(t)
	cases := []struct {
		name string
		want *string
	}{
		{"another issuer", &issuer},
		{"another statement type", &provenance},
	}
	// Check the attestation against each expectation it fails to meet
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			was := *c.want
			*c.want = "https://example.com/other"
			t.Cleanup(func() { *c.want = was })

			err := check(tm, []*bundle.Bundle{b}, subject, signer)

			// Require the attestation turned away
			if !errors.Is(err, ErrUnverified) {
				t.Errorf("check() = %v, want %v", err, ErrUnverified)
			}
		})
	}
}

// bundleType is the artifact type the attestation in testdata goes by in a registry.
const bundleType = "application/vnd.dev.sigstore.bundle.v0.3+json"

// repo is the repository the tests hold attestations in.
const repo = "o3s-vm"

// aRegistry serves an empty registry, and the trusted root in testdata or the failure given, for the test alone.
func aRegistry(t *testing.T, rootErr error) *registrytest.Registry {
	t.Helper()
	tm, _ := fixtures(t)
	r, err := registrytest.New()
	// Stop when the registry fails to come up
	if err != nil {
		t.Fatalf("Setup: registrytest.New() = %v", err)
	}
	t.Cleanup(r.Close)
	was := trustedRoot
	trustedRoot = func() (root.TrustedMaterial, error) { return tm, rootErr }
	t.Cleanup(func() { trustedRoot = was })
	return r
}

// attach puts an artifact of a type beside the manifest with the digest given.
func attach(t *testing.T, r *registrytest.Registry, digest, artifactType string, body []byte) {
	t.Helper()
	// Stop when the artifact fails to publish
	if err := r.PushReferrer(repo, digest, artifactType, body); err != nil {
		t.Fatalf("Setup: PushReferrer() = %v", err)
	}
}

// attestation reads the attestation in testdata as the registry holds it.
func attestation(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "bundle.json"))
	// Stop when the attestation fails to read
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return data
}

// Verify takes the attestation the registry holds beside the manifest, past what else refers to it.
func TestVerifyTakesTheAttestationBesideTheManifest(t *testing.T) {
	r := aRegistry(t, nil)
	attach(t, r, subject, "application/spdx+json", []byte("{}"))
	attach(t, r, subject, bundleType, []byte("no bundle"))
	attach(t, r, subject, bundleType, attestation(t))

	// Require the manifest verified
	if err := Verify(t.Context(), r.Host+"/"+repo, subject, signer); err != nil {
		t.Errorf("Verify() = %v, want nil", err)
	}
}

// A manifest is turned away where the registry holds no attestation beside it, holds one that names another manifest, or
// holds one of another signer.
func TestVerifyTurnsAwayAManifestWithoutAnAttestationOfItsOwn(t *testing.T) {
	other := Signer{Repo: signer.Repo, Workflow: "vm-image-release.yaml", Ref: signer.Ref}
	cases := []struct {
		name, digest string
		beside       string
		signer       Signer
	}{
		{"no attestation", otherSubject, subject, signer},
		{"an attestation of another manifest", otherSubject, otherSubject, signer},
		{"an attestation of another signer", subject, subject, other},
	}
	// Check each manifest
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := aRegistry(t, nil)
			attach(t, r, c.beside, bundleType, attestation(t))

			err := Verify(t.Context(), r.Host+"/"+repo, c.digest, c.signer)

			// Require the manifest turned away
			if !errors.Is(err, ErrUnverified) {
				t.Errorf("Verify() = %v, want %v", err, ErrUnverified)
			}
		})
	}
}

// A registry out of reach leaves the manifest unchecked.
func TestVerifyLeavesAManifestUncheckedWhereTheRegistryIsOutOfReach(t *testing.T) {
	r := aRegistry(t, nil)
	r.Close()

	err := Verify(t.Context(), r.Host+"/"+repo, subject, signer)

	// Require the check unchecked, with its cause named
	if !errors.Is(err, ErrUnchecked) || !errors.Is(err, registry.ErrOutOfReach) {
		t.Errorf("Verify() = %v, want %v and %v", err, ErrUnchecked, registry.ErrOutOfReach)
	}
}

// A trusted root out of reach leaves the manifest unchecked, and the failure names the root's host.
func TestVerifyLeavesAManifestUncheckedWhereTheTrustedRootIsOutOfReach(t *testing.T) {
	r := aRegistry(t, errors.New("refresh failed"))
	attach(t, r, subject, bundleType, attestation(t))

	err := Verify(t.Context(), r.Host+"/"+repo, subject, signer)

	// Require the check unchecked, with its cause named
	if !errors.Is(err, ErrUnchecked) || !strings.Contains(err.Error(), tufHost) {
		t.Errorf("Verify() = %v, want %v naming %q", err, ErrUnchecked, tufHost)
	}
}

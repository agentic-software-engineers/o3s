// Package attest checks that a manifest in a registry carries a build provenance attestation a named GitHub Actions
// workflow signed, the check gh attestation verify --bundle-from-oci makes, in code: the attestation comes from the
// registry that holds the manifest and verifies against Sigstore's public-good trusted root, which the TUF repository
// at tuf-repo-cdn.sigstore.dev hands out.
package attest

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/sigstore/sigstore-go/pkg/bundle"
	"github.com/sigstore/sigstore-go/pkg/fulcio/certificate"
	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/tuf"
	"github.com/sigstore/sigstore-go/pkg/verify"

	"github.com/agentic-software-engineers/o3s/internal/registry"
)

// tufHost is where Sigstore's public-good trusted root comes from.
const tufHost = "tuf-repo-cdn.sigstore.dev"

var (
	// issuer is the OIDC issuer of GitHub Actions, which vouches for the workflow run that signed.
	issuer = "https://token.actions.githubusercontent.com"
	// provenance is the predicate type of SLSA build provenance, the one statement a signer's attestation counts as.
	provenance = "https://slsa.dev/provenance/v1"
)

// ErrUnverified marks a subject that carries no build provenance attestation its signer made.
var ErrUnverified = errors.New("carries no build provenance attestation of")

// ErrUnchecked marks a check that failed to run, which leaves the subject unverified.
var ErrUnchecked = errors.New("attestation stays unchecked")

// trustedRoot hands back Sigstore's public-good trusted root.
var trustedRoot = publicGood

// Signer is the workflow run that has to have signed a subject: a workflow of a repository, run at a ref.
type Signer struct {
	// Repo is the repository as owner/name.
	Repo string
	// Workflow is the workflow's file name in .github/workflows.
	Workflow string
	// Ref is the full ref the workflow ran at, as refs/tags/v1.2.3 or refs/heads/main.
	Ref string
}

// String names the signer as its signing certificate does: the workflow's URL at the ref.
func (s Signer) String() string {
	return "https://github.com/" + s.Repo + "/.github/workflows/" + s.Workflow + "@" + s.Ref
}

// Verify checks that the manifest with the SHA-256 digest given in a repository of a registry carries a build provenance
// attestation its signer made, as the repository holds it beside the manifest. It hands back ErrUnverified for a manifest
// without one, and ErrUnchecked where the attestations or the trusted root stay out of reach.
func Verify(ctx context.Context, repo, digest string, s Signer) error {
	bundles, err := attestations(ctx, repo, digest)
	// Hand back attestations out of reach
	if err != nil {
		return fmt.Errorf("sha256:%s %w: %w", digest, ErrUnchecked, err)
	}
	tm, err := trustedRoot()
	// Hand back a trusted root out of reach, naming where it comes from
	if err != nil {
		return fmt.Errorf("sha256:%s %w, as Sigstore's trusted root from %s is out of reach: %w", digest, ErrUnchecked, tufHost, err)
	}
	return check(tm, bundles, digest, s)
}

// check verifies attestations of the subject with the SHA-256 digest given against a trusted root, and succeeds where
// one of them is build provenance the signer made: its certificate names the signer's workflow at its ref, GitHub
// Actions as the issuer and the signer's repository as the source, a certificate transparency log and Sigstore's log
// saw it, and its statement names the subject.
func check(tm root.TrustedMaterial, bundles []*bundle.Bundle, digest string, s Signer) error {
	sum, err := hex.DecodeString(digest)
	// Turn away a digest that fails to decode
	if err != nil {
		return fmt.Errorf("sha256:%s: %w", digest, err)
	}
	v, err := verify.NewVerifier(tm, verify.WithSignedCertificateTimestamps(1), verify.WithTransparencyLog(1), verify.WithObserverTimestamps(1))
	// Hand back a trusted root the verifier turns away
	if err != nil {
		return err
	}
	san, err := verify.NewSANMatcher(s.String(), "")
	// Hand back a signer that fails to match
	if err != nil {
		return err
	}
	iss, err := verify.NewIssuerMatcher(issuer, "")
	// Hand back an issuer that fails to match
	if err != nil {
		return err
	}
	id, err := verify.NewCertificateIdentity(san, iss, certificate.Extensions{SourceRepositoryURI: "https://github.com/" + s.Repo})
	// Hand back an identity that fails to build
	if err != nil {
		return err
	}
	policy := verify.NewPolicy(verify.WithArtifactDigest("sha256", sum), verify.WithCertificateIdentity(id))
	// Take the first attestation that is build provenance the signer made
	for _, b := range bundles {
		r, err := v.Verify(b, policy)
		// Take build provenance alone, so no other statement the workflow signs counts
		if err == nil && r.Statement != nil && r.Statement.GetPredicateType() == provenance {
			return nil
		}
	}
	return fmt.Errorf("sha256:%s %w %s", digest, ErrUnverified, s)
}

// attestations reads the attestations a repository of a registry holds beside the manifest with the SHA-256 digest
// given, without a login. A manifest nothing refers to has none.
func attestations(ctx context.Context, repo, digest string) ([]*bundle.Bundle, error) {
	raw, err := registry.Bundles(ctx, repo, digest)
	// Hand back attestations out of reach
	if err != nil {
		return nil, err
	}
	bundles := make([]*bundle.Bundle, 0, len(raw))
	// Read every attestation, leaving out one that fails to read
	for _, data := range raw {
		var b bundle.Bundle
		// Leave out an attestation that fails to read
		if err := b.UnmarshalJSON(data); err != nil {
			continue
		}
		bundles = append(bundles, &b)
	}
	return bundles, nil
}

// publicGood fetches Sigstore's public-good trusted root through its TUF repository, starting from the root sigstore-go
// carries and keeping the repository's metadata in the user's cache. A refresh that fails, or metadata past its
// expiry, fails.
func publicGood() (root.TrustedMaterial, error) {
	cache, err := os.UserCacheDir()
	// Hand back a cache that stays unknown
	if err != nil {
		return nil, err
	}
	client, err := tuf.New(tuf.DefaultOptions().WithCachePath(filepath.Join(cache, "o3s", "sigstore")))
	// Hand back a repository out of reach
	if err != nil {
		return nil, err
	}
	return root.GetTrustedRoot(client)
}

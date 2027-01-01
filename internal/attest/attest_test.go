package attest

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sigstore/sigstore-go/pkg/bundle"
	"github.com/sigstore/sigstore-go/pkg/root"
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

// aStore serves GitHub's attestation store with the answer given and the requests it has left, where given, and the
// trusted root in testdata or the failure given, for the test alone.
func aStore(t *testing.T, status int, remaining, body string, rootErr error) {
	t.Helper()
	tm, _ := fixtures(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Answer only the subject's attestations
		if r.URL.Path != "/repos/"+signer.Repo+"/attestations/sha256:"+subject {
			http.NotFound(w, r)
			return
		}
		// Name the requests left where the case gives them
		if remaining != "" {
			w.Header().Set("X-RateLimit-Remaining", remaining)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	was, wasRoot := api, trustedRoot
	api = srv.URL
	trustedRoot = func() (root.TrustedMaterial, error) { return tm, rootErr }
	t.Cleanup(func() { api, trustedRoot = was, wasRoot })
}

// storeAnswer is the store's answer that holds the attestation in testdata.
func storeAnswer(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "bundle.json"))
	// Stop when the attestation fails to read
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return `{"attestations":[{"bundle":` + string(data) + `}]}`
}

// Verify takes the subject's attestations from GitHub's store and checks them against the trusted root.
func TestVerifyTakesTheAttestationFromTheStore(t *testing.T) {
	aStore(t, http.StatusOK, "", storeAnswer(t), nil)

	// Require the subject verified
	if err := Verify(t.Context(), subject, signer); err != nil {
		t.Errorf("Verify() = %v, want nil", err)
	}
}

// A subject the store knows nothing of carries no attestation.
func TestVerifyTurnsAwayASubjectWithoutAttestations(t *testing.T) {
	aStore(t, http.StatusOK, "", storeAnswer(t), nil)

	err := Verify(t.Context(), otherSubject, signer)

	// Require the subject turned away
	if !errors.Is(err, ErrUnverified) {
		t.Errorf("Verify() = %v, want %v", err, ErrUnverified)
	}
}

// A store that limits requests, one that refuses otherwise, and a trusted root out of reach leave the subject
// unchecked, each failure named by its cause: the rate limit only where the store says none are left, and the root's
// host.
func TestVerifyLeavesASubjectUncheckedWhereTheCheckFailsToRun(t *testing.T) {
	cases := []struct {
		name      string
		status    int
		remaining string
		rootErr   error
		names     string
	}{
		{"a store that limits requests", http.StatusForbidden, "0", nil, "limits requests without a login"},
		{"a store that refuses otherwise", http.StatusForbidden, "", nil, "answers 403"},
		{"a trusted root out of reach", http.StatusOK, "", errors.New("refresh failed"), tufHost},
	}
	// Run the check against each failure
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			aStore(t, c.status, c.remaining, storeAnswer(t), c.rootErr)

			err := Verify(t.Context(), subject, signer)

			// Require the check unchecked, with its cause named
			if !errors.Is(err, ErrUnchecked) || !strings.Contains(err.Error(), c.names) {
				t.Errorf("Verify() = %v, want %v naming %q", err, ErrUnchecked, c.names)
			}
		})
	}
}

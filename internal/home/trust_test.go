package home_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/home"
)

// The stack's trust file names every variable tools read their trusted CAs from, once each.
func TestTrustVariablesNameTheStacksTrustFile(t *testing.T) {
	got := home.TrustVariables()

	// Require the variables the common tools read
	for _, want := range []string{"SSL_CERT_FILE", "NODE_EXTRA_CA_CERTS", "REQUESTS_CA_BUNDLE", "CURL_CA_BUNDLE"} {
		// Report a variable the list lacks
		if !slices.Contains(got, want) {
			t.Errorf("TrustVariables() = %v, lacks %s", got, want)
		}
	}

	// Require each variable once
	if len(slices.Compact(slices.Sorted(slices.Values(got)))) != len(got) {
		t.Errorf("TrustVariables() = %v, names a variable twice", got)
	}
}

// The proxy's CA lands in the trust feature's folder, and a later CA takes its place.
func TestTrustCAPutsTheCertIntoTheTrustFeature(t *testing.T) {
	dir := anInitializedHome(t)
	cert := filepath.Join(t.TempDir(), "ca.crt")
	// Hand each certificate in turn to the home
	for _, value := range []string{fixture.Message, fixture.TokenValue} {
		// Stop when the certificate stays unwritten
		if err := os.WriteFile(cert, []byte(value), 0o600); err != nil {
			t.Fatalf("Setup: %v", err)
		}

		err := home.TrustCA(dir, cert)

		got, _ := os.ReadFile(filepath.Join(dir, ".devcontainer", filepath.FromSlash(home.TrustCert)))
		// Require the certificate as the proxy holds it
		if err != nil || string(got) != value {
			t.Errorf("TrustCA() = %v, trust feature holds %q, want %q", err, got, value)
		}
	}
}

// A machine that lacks the proxy's CA leaves the trust feature without one.
func TestTrustCALeavesAHomeWithoutACA(t *testing.T) {
	dir := anInitializedHome(t)

	err := home.TrustCA(dir, filepath.Join(t.TempDir(), "ca.crt"))

	_, stat := os.Stat(filepath.Join(dir, ".devcontainer", filepath.FromSlash(home.TrustCert)))
	// Require no failure and no certificate
	if err != nil || stat == nil {
		t.Errorf("TrustCA() = %v, stat = %v, want no failure and no certificate", err, stat)
	}
}

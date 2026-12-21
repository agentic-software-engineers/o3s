package home_test

import (
	"slices"
	"testing"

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

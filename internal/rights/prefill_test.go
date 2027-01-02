package rights_test

import (
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/rights"
)

// GitHub's page of fine-grained tokens comes filled in with the name, the description, the days and each permission
// at its level, and a right without a level stays out, as the page has no field for it.
func TestPrefilledFillsInGitHubsPage(t *testing.T) {
	p := rights.Prefill{Name: fixture.Secret, Description: fixture.SecretPurpose, Days: fixture.TokenDays, Need: []string{fixture.Permission + ":" + fixture.Right, fixture.Right}}

	got, err := url.Parse(rights.Prefilled(rights.NewFineGrained, p))

	// Stop when the page fails to read as an address
	if err != nil {
		t.Fatalf("Prefilled() = %v", err)
	}
	want := url.Values{"name": {fixture.Secret}, "description": {fixture.SecretPurpose}, "expires_in": {strconv.Itoa(fixture.TokenDays)}, fixture.Permission: {fixture.Right}}
	// Require every field the page takes, and nothing else
	if diff := cmp.Diff(want, got.Query()); diff != "" {
		t.Errorf("Prefilled() query (-want +got):\n%s", diff)
	}
}

// A name and a description longer than the page takes are cut to its length.
func TestPrefilledCutsTheFieldsToThePagesLength(t *testing.T) {
	p := rights.Prefill{Name: strings.Repeat("n", 50), Description: strings.Repeat("d", 2000)}

	got, _ := url.Parse(rights.Prefilled(rights.NewFineGrained, p))

	// Require the name and the description at the page's length
	if n, d := len(got.Query().Get("name")), len(got.Query().Get("description")); n != 40 || d != 1024 {
		t.Errorf("Prefilled() name and description = %d and %d characters, want 40 and 1024", n, d)
	}
}

// Any other page comes back as it is, as it names no fields to fill in.
func TestPrefilledLeavesOtherPagesAsTheyAre(t *testing.T) {
	// Report a page that changed
	if got := rights.Prefilled(fixture.TokenSettings, rights.Prefill{Name: fixture.Secret, Days: fixture.TokenDays}); got != fixture.TokenSettings {
		t.Errorf("Prefilled() = %q, want %q", got, fixture.TokenSettings)
	}
}

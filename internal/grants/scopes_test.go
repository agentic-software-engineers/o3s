package grants_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/grants"
)

// What each sign-in's newest grant holds reads from the grants file: the scopes as its token endpoint named them,
// spaced as RFC 6749 section 3.3 lists them or comma-separated as GitHub's answers do, and unknown scopes where the
// answer names none.
func TestNewestReadsWhatEachSignInsNewestGrantHolds(t *testing.T) {
	k, _, path := aKeep(t)
	grant := func(name, media, body string) {
		t.Helper()
		// Stop when the grant stays unkept
		if _, err := k.Grant(name, grants.Exchange{}, grants.Answer{Media: media, Body: []byte(body)}); err != nil {
			t.Fatalf("Setup: Grant(%s) = %v", name, err)
		}
	}
	grant(fixture.SignIn, "application/json", `{"access_token": "`+fixture.ExchangedToken+`", "scope": "read"}`)
	grant(fixture.SignIn, "application/json", `{"access_token": "`+fixture.ExchangedToken+`", "scope": "repo gist"}`)
	grant(fixture.VerifiedSignIn, "application/x-www-form-urlencoded", "access_token="+fixture.ExchangedToken+"&scope=repo%2Cread%3Aorg&token_type=bearer")
	grant(fixture.Secret, "application/json", `{"access_token": "`+fixture.ExchangedToken+`"}`)

	got, err := grants.Newest(path)

	want := map[string]grants.Held{
		fixture.SignIn:         {Scopes: []string{"repo", "gist"}, Named: true},
		fixture.VerifiedSignIn: {Scopes: []string{"repo", "read:org"}, Named: true},
		fixture.Secret:         {},
	}
	// Require the newest scopes of each sign-in, unknown where its answer names none
	if diff := cmp.Diff(want, got); err != nil || diff != "" {
		t.Errorf("Scopes = %v, (-want +got):\n%s", err, diff)
	}
}

// A home without a grants file holds no grant.
func TestNewestOfAHomeWithoutGrantsIsNone(t *testing.T) {
	_, _, path := aKeep(t)

	got, err := grants.Newest(path)

	// Require none
	if err != nil || len(got) != 0 {
		t.Errorf("Scopes = %v, %v, want none", got, err)
	}
}

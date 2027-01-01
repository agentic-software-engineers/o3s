package grants_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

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

// A refresh whose answer leaves the scope out keeps the scopes of the grant it refreshes, as RFC 6749 section 6 treats
// an omitted scope as the one granted at first, and a refresh that names scopes takes them.
func TestNewestKeepsTheScopesThroughARefreshThatLeavesThemOut(t *testing.T) {
	k, c, path := aKeep(t)
	body, _ := json.Marshal(map[string]any{"access_token": fixture.SignedToken, "refresh_token": fixture.PrefixedToken, "expires_in": 3600, "scope": "repo gist"})
	out, err := k.Grant(fixture.SignIn, grants.Exchange{}, grants.Answer{Media: "application/json", Body: body})
	// Stop when the grant fails
	if err != nil {
		t.Fatalf("Setup: Grant() = %v", err)
	}
	access := fields(t, out)["access_token"].(string)
	refresh := func(a grants.Answer) map[string]grants.Held {
		t.Helper()
		c.move(time.Hour)
		// Stop when the refresh fails
		if _, err := k.Resolve(t.Context(), fixture.SignIn, access, func(context.Context, grants.Exchange, string) (grants.Answer, error) { return a, nil }); err != nil {
			t.Fatalf("Setup: Resolve() = %v", err)
		}
		held, _ := grants.Newest(path)
		return held
	}

	kept := refresh(anAnswer(fixture.ExchangedToken, fixture.RefreshToken))
	narrowed, _ := json.Marshal(map[string]any{"access_token": fixture.ExchangedToken, "expires_in": 3600, "scope": "repo"})
	taken := refresh(grants.Answer{Media: "application/json", Body: narrowed})

	// Require the first scopes kept, then the ones the second refresh names
	if !kept[fixture.SignIn].Named || !cmp.Equal([]string{"repo", "gist"}, kept[fixture.SignIn].Scopes) || !cmp.Equal([]string{"repo"}, taken[fixture.SignIn].Scopes) {
		t.Errorf("after a refresh without scopes %+v, after one with scopes %+v", kept, taken)
	}
}

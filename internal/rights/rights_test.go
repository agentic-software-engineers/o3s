package rights_test

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/rights"
)

// A token endpoint's answer names an OAuth grant's rights in its scope, and an app's installation token's rights in its
// permissions, beside the repositories it reaches and when it ends.
func TestFromAnswerReadsTheRightsAnAnswerNames(t *testing.T) {
	for name, c := range map[string]struct {
		answer string
		want   rights.Rights
		named  bool
	}{
		"oauth scope": {
			answer: `{"access_token":"` + fixture.TokenValue + `","scope":"` + fixture.Right + ` ` + fixture.OtherRight + `"}`,
			want:   rights.Rights{Kind: rights.OAuth, Rights: []string{fixture.Right, fixture.OtherRight}},
			named:  true,
		},
		"app permissions": {
			answer: `{"token":"` + fixture.TokenValue + `","expires_at":"` + fixture.InAnHourText + `","permissions":{"metadata":"` + fixture.Right + `","` + fixture.Permission + `":"` + fixture.OtherRight + `"},"repositories":[{"full_name":"` + fixture.Repo + `"}]}`,
			want:   rights.Rights{Kind: rights.App, Rights: []string{fixture.Permission + ":" + fixture.OtherRight, "metadata:" + fixture.Right}, Repositories: []string{fixture.Repo}, Expires: fixture.InAnHour},
			named:  true,
		},
		"scope with commas": {
			answer: `{"access_token":"` + fixture.TokenValue + `","scope":"` + fixture.Right + `,` + fixture.OtherRight + `"}`,
			want:   rights.Rights{Kind: rights.OAuth, Rights: []string{fixture.Right, fixture.OtherRight}},
			named:  true,
		},
		"no rights": {
			answer: `{"access_token":"` + fixture.TokenValue + `"}`,
		},
		"form": {
			answer: "access_token=" + fixture.TokenValue + "&scope=" + fixture.Right,
			want:   rights.Rights{Kind: rights.OAuth, Rights: []string{fixture.Right}},
			named:  true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			got, named := rights.FromAnswer([]byte(c.answer))
			// Require the rights, the repositories and the end the answer names, and whether it names any
			if named != c.named || !cmp.Equal(got, c.want) {
				t.Errorf("FromAnswer(%s) = %+v, %v, want %+v, %v", c.answer, got, named, c.want, c.named)
			}
		})
	}
}

// A classic token's answers name its rights in a header, and a token whose answers leave the header out, as a
// fine-grained one does, holds rights the read cannot know, which the page the feature names lists.
func TestFromHeaderReadsTheRightsTheHeaderNames(t *testing.T) {
	named := http.Header{}
	named.Set(rights.ScopesHeader, fixture.Right+", "+fixture.OtherRight)
	for name, c := range map[string]struct {
		header http.Header
		want   rights.Rights
	}{
		"classic":      {header: named, want: rights.Rights{Kind: rights.Classic, Rights: []string{fixture.Right, fixture.OtherRight}}},
		"fine-grained": {header: http.Header{}, want: rights.Rights{Kind: rights.FineGrained, Unknown: true, Link: fixture.TokenSettings}},
	} {
		t.Run(name, func(t *testing.T) {
			// Require the rights the header names, or the link where it names none
			if got := rights.FromHeader(c.header, rights.ScopesHeader, fixture.TokenSettings); !cmp.Equal(got, c.want) {
				t.Errorf("FromHeader = %+v, want %+v", got, c.want)
			}
		})
	}
}

// A token holds more than its features declare where it holds a right none of them needs, or a permission at a higher
// level than the one they need, every right it holds where they need none.
func TestBeyondNamesTheRightsAFeatureLeavesOut(t *testing.T) {
	write, read := fixture.Permission+":"+fixture.OtherRight, fixture.Permission+":"+fixture.Right
	for name, c := range map[string]struct {
		held, need, want []string
	}{
		"within":       {held: []string{fixture.Right}, need: []string{fixture.Right, fixture.OtherRight}},
		"beyond":       {held: []string{fixture.Right, fixture.OtherRight}, need: []string{fixture.Right}, want: []string{fixture.OtherRight}},
		"higher level": {held: []string{write}, need: []string{read}, want: []string{write}},
		"lower level":  {held: []string{read}, need: []string{write}},
		"empty need":   {held: []string{fixture.Right, write}, want: []string{fixture.Right, write}},
		"nothing held": {need: []string{fixture.Right}},
	} {
		t.Run(name, func(t *testing.T) {
			// Require exactly the rights beyond the declared ones
			if got := rights.Beyond(c.held, c.need); !cmp.Equal(got, c.want) {
				t.Errorf("Beyond(%q, %q) = %q, want %q", c.held, c.need, got, c.want)
			}
		})
	}
}

// The record keeps each token's rights by its name with the moment of their read, a later read of one name replacing
// the one before, and reads as empty before its first write.
func TestTheRecordKeepsEachTokensRights(t *testing.T) {
	path := filepath.Join(t.TempDir(), rights.File)
	empty, err := rights.Load(path)
	// Require a record yet to be written to read as empty
	if err != nil || len(empty) != 0 {
		t.Fatalf("Load before the first write = %v, %v, want none", empty, err)
	}
	first := rights.Rights{Kind: rights.Classic, Rights: []string{fixture.Right}, Read: fixture.Now}
	later := rights.Rights{Kind: rights.FineGrained, Unknown: true, Link: fixture.TokenSettings, Read: fixture.InAnHour}
	other := rights.Rights{Kind: rights.OAuth, Rights: []string{fixture.OtherRight}, Read: fixture.Now}
	// Write the reads in turn
	for _, w := range []struct {
		name string
		r    rights.Rights
	}{{fixture.Secret, first}, {fixture.SignIn, other}, {fixture.Secret, later}} {
		// Stop at a read that fails to write
		if err := rights.Keep(path, w.name, w.r); err != nil {
			t.Fatalf("Keep(%s) = %v", w.name, err)
		}
	}
	got, err := rights.Load(path)
	want := map[string]rights.Rights{fixture.Secret: later, fixture.SignIn: other}
	// Require the latest read of each name
	if err != nil || !cmp.Equal(got, want) {
		t.Errorf("Load = %+v, %v, want %+v", got, err, want)
	}
}

// The host reads a token's rights by asking the endpoint the feature names with the real token, taking them from the
// header the feature names, or the page that lists them where the answer leaves it out, and dates the read. The end
// the answer names in its own header comes along, and an end in another form stays unread.
func TestAskReadsTheRightsAnEndpointNames(t *testing.T) {
	ends := fixture.Now.Add(30 * 24 * time.Hour).Truncate(time.Second)
	for name, c := range map[string]struct {
		header, expires string
		want            rights.Rights
	}{
		"classic":      {header: fixture.Right + ", " + fixture.OtherRight, want: rights.Rights{Kind: rights.Classic, Rights: []string{fixture.Right, fixture.OtherRight}, Read: fixture.Now}},
		"fine-grained": {want: rights.Rights{Kind: rights.FineGrained, Unknown: true, Link: fixture.TokenSettings, Read: fixture.Now}},
		"dated":        {expires: ends.In(time.FixedZone("", -7*60*60)).Format("2006-01-02 15:04:05 -0700"), want: rights.Rights{Kind: rights.FineGrained, Unknown: true, Link: fixture.TokenSettings, Expires: ends, Read: fixture.Now}},
		"undated":      {expires: fixture.Message, want: rights.Rights{Kind: rights.FineGrained, Unknown: true, Link: fixture.TokenSettings, Read: fixture.Now}},
	} {
		t.Run(name, func(t *testing.T) {
			var sent string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				sent = r.Header.Get("Authorization")
				// Name the rights where the case holds some
				if c.header != "" {
					w.Header().Set(fixture.RightsHeader, c.header)
				}
				// Name the token's end where the case holds one
				if c.expires != "" {
					w.Header().Set(rights.ExpiresHeader, c.expires)
				}
			}))
			defer srv.Close()
			got, err := rights.Ask(t.Context(), srv.Client(), srv.URL, fixture.RightsHeader, fixture.TokenSettings, fixture.TokenValue, fixture.Now)
			// Require the rights the answer names, dated by the read
			if err != nil || !cmp.Equal(got, c.want) {
				t.Errorf("Ask = %+v, %v, want %+v", got, err, c.want)
			}
			// Require the real token on the request
			if sent != "Bearer "+fixture.TokenValue {
				t.Errorf("Authorization = %q, want the token as a bearer", sent)
			}
		})
	}
}

// An endpoint that turns the token away names no rights, so the read hands back the status instead of a guess.
func TestAskTurnsAwayARefusedRead(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	// Require an error for a refused token
	if got, err := rights.Ask(t.Context(), srv.Client(), srv.URL, fixture.RightsHeader, fixture.TokenSettings, fixture.TokenValue, fixture.Now); err == nil {
		t.Errorf("Ask = %+v, want an error", got)
	}
}

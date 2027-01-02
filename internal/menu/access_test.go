package menu

import (
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/access"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// A sign-in's row names its state and what its grant may do: the scopes its token endpoint named, none where it named
// none or the host holds no grant, and unknown where the answer names none or the tokens pass through the host unkept.
func TestASignInsRowNamesWhatItsGrantMayDo(t *testing.T) {
	tests := map[string]struct {
		s    access.SignIn
		want []string
	}{
		"scoped":        {access.SignIn{Name: fixture.SignIn, StandIns: true, SignedIn: true, Scopes: []string{"repo", "gist"}, ScopesNamed: true}, []string{"signed in", "repo, gist"}},
		"named none":    {access.SignIn{Name: fixture.SignIn, StandIns: true, SignedIn: true, ScopesNamed: true}, []string{"signed in", none}},
		"unnamed":       {access.SignIn{Name: fixture.SignIn, StandIns: true, SignedIn: true}, []string{"signed in", unknown}},
		"not signed in": {access.SignIn{Name: fixture.SignIn, StandIns: true}, []string{"not signed in", none}},
		"passing":       {access.SignIn{Name: fixture.VerifiedSignIn, Passthrough: true}, []string{"passthrough", unknown}},
		"off":           {access.SignIn{Name: fixture.VerifiedSignIn}, []string{"off", none}},
	}
	// Check every sign-in
	for name, tt := range tests {
		// Require its state and its scopes
		if got := Plain(SignInAccessRow(tt.s)); !cmp.Equal(tt.want, got) {
			t.Errorf("%s: row = %v, want %v", name, got, tt.want)
		}
	}
}

// A secret's row names the host that named its scopes, the scopes and since when, or that they stay unknown until its first use.
func TestASecretsRowNamesWhatTheForgeSaysItMayDo(t *testing.T) {
	named := Plain(SecretAccessRow(access.Secret{Name: fixture.Secret, Host: fixture.Host, Scopes: []string{"repo", "user"}, Since: fixture.Now.Add(-time.Hour)}, fixture.Now))
	unnamed := Plain(SecretAccessRow(access.Secret{Name: fixture.OtherSecret}, fixture.Now))

	// Require the host with the scopes and their age, and the wait for the first use
	if want := [][]string{{fixture.Host, "repo, user", "1h ago"}, {none, untilFirstUse, "not yet"}}; !cmp.Equal(want, [][]string{named, unnamed}) {
		t.Errorf("rows = %v, %v, want %v", named, unnamed, want)
	}
}

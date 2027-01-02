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

// A feature's row names it without its store and its tag, and everything it widens, the full privileges first.
func TestAWideningsRowNamesWhatTheFeatureWidens(t *testing.T) {
	tests := map[string]struct {
		w    access.Widening
		want []string
	}{
		"privileged": {access.Widening{Feature: fixture.Store + "/" + fixture.Feature + ":1", Privileged: true}, []string{fixture.Feature, "privileged ! full privileges"}},
		"each": {
			access.Widening{Feature: fixture.Store + "/" + fixture.OtherFeature, Privileged: true, CapAdd: []string{fixture.Capability}, SecurityOpt: []string{fixture.SecurityOption}, Mounts: []string{fixture.VolumeMount}},
			[]string{fixture.OtherFeature, "privileged ! full privileges, adds " + fixture.Capability + ", sets " + fixture.SecurityOption + ", mounts a volume at /var/lib/example"},
		},
		"folder":  {access.Widening{Feature: fixture.Feature, Mounts: []string{"type=bind,src=/srv/example,dst=/example"}}, []string{fixture.Feature, "mounts /srv/example at /example"}},
		"nowhere": {access.Widening{Feature: fixture.Store + "/" + fixture.Feature + "@sha256:" + fixture.ImageSum, Mounts: []string{"example"}}, []string{fixture.Feature, "mounts example"}},
	}
	// Check every feature
	for name, tt := range tests {
		// Require its name and what it widens
		if got := Plain(WideningRow(tt.w)); !cmp.Equal(tt.want, got) {
			t.Errorf("%s: row = %q, want %q", name, got, tt.want)
		}
	}
}

// A cage whose features stay unread says so in a row of its own, and one free of widening has no row.
func TestWideningRowsTellUnknownFromNone(t *testing.T) {
	unread, free := WideningRows(nil), WideningRows([]access.Widening{})

	// Require the row that says so, and none
	if len(unread) != 1 || !cmp.Equal(Plain(unread[0]), []string{unknown, wideningUnread}) || len(free) != 0 {
		t.Errorf("rows = %v, %v, want one that says unknown, and none", unread, free)
	}
}

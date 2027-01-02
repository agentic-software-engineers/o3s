package menu

import (
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/access"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/status"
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
		"unnamed":       {access.SignIn{Name: fixture.SignIn, StandIns: true, SignedIn: true}, []string{"signed in", string(status.RightsUnknown)}},
		"not signed in": {access.SignIn{Name: fixture.SignIn, StandIns: true}, []string{"not signed in", none}},
		"passing":       {access.SignIn{Name: fixture.VerifiedSignIn, Passthrough: true}, []string{"passthrough", string(status.RightsUnknown)}},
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
	if want := [][]string{{fixture.Host, "repo, user", "1h ago", noNeed, unnamedEnd}, {none, untilFirstUse, "not yet", string(status.RightsUnknown), unnamedEnd}}; !cmp.Equal(want, [][]string{named, unnamed}) {
		t.Errorf("rows = %v, %v, want %v", named, unnamed, want)
	}
}

// A secret's row marks the rights it holds beyond what the features declare, none where the declared need covers them
// all, and names the rights of a fine-grained token unknown with the page that lists them.
func TestASecretsRowMarksRightsBeyondTheFeatures(t *testing.T) {
	beyond := Plain(SecretAccessRow(access.Secret{Name: fixture.Secret, Kind: access.Classic, Host: fixture.Host, Scopes: []string{"repo", "admin:org"}, More: []string{"admin:org"}, Declared: true, Since: fixture.Now.Add(-time.Hour)}, fixture.Now))
	within := Plain(SecretAccessRow(access.Secret{Name: fixture.Secret, Kind: access.Classic, Host: fixture.Host, Scopes: []string{"repo"}, Declared: true, Since: fixture.Now.Add(-time.Hour)}, fixture.Now))
	fine := Plain(SecretAccessRow(access.Secret{Name: fixture.OtherSecret, Kind: access.FineGrained, Link: fixture.TokenSettings}, fixture.Now))
	unlinked := Plain(SecretAccessRow(access.Secret{Name: fixture.OtherSecret, Kind: access.FineGrained}, fixture.Now))
	ended := Plain(SecretAccessRow(access.Secret{Name: fixture.OtherSecret, Kind: access.FineGrained, Expires: fixture.LongAgoText}, fixture.Now))

	want := [][]string{{fixture.Host, "repo, admin:org", "1h ago", "admin:org " + string(status.More), unnamedEnd}, {fixture.Host, "repo", "1h ago", none, unnamedEnd}, {none, "see " + fixture.TokenSettings + " " + string(status.RightsUnknown), "not yet", string(status.RightsUnknown), unnamedEnd}, {none, string(status.RightsUnknown), "not yet", string(status.RightsUnknown), unnamedEnd}}
	want = append(want, []string{none, string(status.RightsUnknown), "not yet", string(status.RightsUnknown), "since " + fixture.LongAgo.Format(time.DateOnly) + " " + string(status.Expired)})
	// Require the rights beyond the features, the fine-grained token's rights unknown with its page where it has one,
	// and its end marked once it has come
	if got := [][]string{beyond, within, fine, unlinked, ended}; !cmp.Equal(want, got) {
		t.Errorf("rows = %v, want %v", got, want)
	}
}

// A key's row names its kind, what it logs in to and signs, and each window open for it with its end.
func TestAKeysRowNamesItsWindows(t *testing.T) {
	k := access.Key{Name: fixture.Key, Kind: config.KeySSH, Destinations: []string{fixture.SSHHost}, Namespaces: []string{fixture.Namespace}, Open: []access.Window{{Target: fixture.Namespace, Until: fixture.InAnHour}}}

	got := Plain(KeyAccessRow(k, fixture.Now))

	want := []string{"ssh", fixture.SSHHost, fixture.Namespace, fixture.Namespace + " until " + config.ClosesAt(config.EndTime(fixture.InAnHour), fixture.Now)}
	// Require the kind, the destinations, the namespaces and the open window
	if !cmp.Equal(want, got) {
		t.Errorf("row = %v, want %v", got, want)
	}
}

// What this machine hands the cage shows how and by which way, and a feature that widens the cage names each limit it
// lifts.
func TestTheRowsNameWhatWidensTheCage(t *testing.T) {
	forward := Plain(ForwardRow(access.Forward{What: fixture.HomeDir, Mode: access.ReadOnly, Via: access.Engine}))
	tracked := Plain(ForwardRow(access.Forward{What: "SSH agent", Mode: access.Forwarded, Via: "VS Code", Issue: "#160"}))
	widen := Plain(WideningRow(access.Widening{Feature: fixture.Feature, Privileged: true, CapAdd: []string{fixture.Capability}, SecurityOpt: []string{fixture.SecurityOption}, Mounts: []string{fixture.VolumeMount, "type=bind,src=/srv/example,dst=/example", "example"}}))
	limited := Plain(WideningRow(access.Widening{Feature: fixture.OtherFeature, CapAdd: []string{fixture.Capability}}))

	want := [][]string{{"read-only", "engine", none}, {"forwarded", "VS Code", "#160"}, {"full privileges", "cap " + fixture.Capability + ", " + fixture.SecurityOption + ", mount volume at /var/lib/example, mount /srv/example at /example, mount example"}, {"usual", "cap " + fixture.Capability}}
	// Require the mode, the way and the issue that tracks it, and every limit the feature lifts
	if got := [][]string{forward, tracked, widen, limited}; !cmp.Equal(want, got) {
		t.Errorf("rows = %v, want %v", got, want)
	}
}

// The cells of rights beyond the need and of rights out of the host's reach carry a state, which the screen marks, and a
// cell the features' need covers carries none.
func TestRightsCellsCarryTheirState(t *testing.T) {
	beyond := SecretAccessRow(access.Secret{Name: fixture.Secret, Kind: access.Classic, Host: fixture.Host, Scopes: []string{"repo", "admin:org"}, More: []string{"admin:org"}, Declared: true, Since: fixture.Now}, fixture.Now)
	within := SecretAccessRow(access.Secret{Name: fixture.Secret, Kind: access.Classic, Host: fixture.Host, Scopes: []string{"repo"}, Declared: true, Since: fixture.Now}, fixture.Now)
	fine := SecretAccessRow(access.Secret{Name: fixture.OtherSecret, Kind: access.FineGrained, Link: fixture.TokenSettings}, fixture.Now)
	unnamed := SignInAccessRow(access.SignIn{Name: fixture.SignIn, StandIns: true, SignedIn: true})

	got := []status.Word{beyond[3].State, within[3].State, fine[1].State, fine[3].State, unnamed[1].State}

	want := []status.Word{status.More, "", status.RightsUnknown, status.RightsUnknown, status.RightsUnknown}
	// Require the state of each rights cell
	if !cmp.Equal(want, got) {
		t.Errorf("states = %q, want %q", got, want)
	}
}

// Something this machine forwards into the cage shows marked, as it widens what the cage holds, and something the
// cage keeps out shows as it stands.
func TestAForwardShowsMarked(t *testing.T) {
	forwarded := ForwardRow(access.Forward{What: "SSH agent", Mode: access.Forwarded, Via: "VS Code"})
	refused := ForwardRow(access.Forward{What: "SSH agent", Mode: access.Refused, Via: "VS Code"})

	// Require the mark on the forward alone, and each row plain as it reads
	if forwarded[0].State != status.Forwarded || refused[0].State != "" || !cmp.Equal(Plain(forwarded), []string{"forwarded", "VS Code", "none"}) || !cmp.Equal(Plain(refused), []string{"refused", "VS Code", "none"}) {
		t.Errorf("rows = %+v, %+v, want the forward marked alone", forwarded, refused)
	}
}

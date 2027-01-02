package service_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/access"
	"github.com/agentic-software-engineers/o3s/internal/blocked"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/grants"
	"github.com/agentic-software-engineers/o3s/internal/rights"
	"github.com/agentic-software-engineers/o3s/internal/service"
	"github.com/agentic-software-engineers/o3s/internal/tokenscopes"
)

// ownBuild is what every allowlist lets the image's build reach for o3s's own tools.
func ownBuild() []access.Reach {
	var out []access.Reach
	// List every host a new allowlist holds
	for _, h := range config.New().Hosts {
		out = append(out, access.Reach{Phase: config.Build, Host: h.Name, Ports: h.Ports, NeededBy: h.Reasons(config.Build)})
	}
	return out
}

// The access lists every host the proxy lets the cage reach in each phase, as the live policy holds it: the hosts
// still open with the secrets the proxy injects there by name, the endpoints of the sign-ins that run, and no host or
// binding whose end has come.
func TestSnapshotListsWhatTheCageReaches(t *testing.T) {
	build := open(fixture.Host)
	build.Phase = config.Build
	timed := carrying(fixture.Host, fixture.Secret, fixture.HeaderSite)
	timed.Expires = fixture.FarAheadText
	closed := open(fixture.NewHost)
	closed.Expires = fixture.LongAgoText
	ended := carrying(fixture.NextHost, fixture.OtherSecret, fixture.HeaderSite)
	ended.Secrets[0].Expires = fixture.LongAgoText
	h := homeWith(t, []config.Change{build, timed, closed, ended}, fixture.Secret+"="+fixture.TokenValue)
	h.signIns(t, signIn(fixture.SignIn, true, false))

	got := service.Load(h.files, h.logger()).Access(fixture.Now, nil, nil, nil)

	want := access.Access{SignIns: []access.SignIn{{Name: fixture.SignIn, StandIns: true}}, Secrets: []access.Secret{{Name: fixture.Secret}}, Reach: []access.Reach{
		{Phase: config.Run, Host: fixture.Host, Ports: []int{fixture.Port}, Secrets: []string{fixture.Secret}, Until: fixture.FarAheadText, NeededBy: []string{"user"}},
		{Phase: config.Run, Host: fixture.NextHost, Ports: []int{fixture.Port}, NeededBy: []string{"user"}},
		{Phase: config.Run, Host: fixture.OtherHost, Ports: []int{config.TokenPort}, NeededBy: []string{"user"}},
		{Phase: config.Run, Host: fixture.ThirdHost, Ports: []int{config.TokenPort}, NeededBy: []string{"user"}},
		{Phase: config.Build, Host: fixture.Host, Ports: []int{fixture.Port}, Until: fixture.FarAheadText, NeededBy: []string{"user"}},
	}}
	want.Reach = append(want.Reach, ownBuild()...)
	want.Keys, want.Blocked, want.FromMachine, want.Widen = []access.Key{}, []blocked.Name{}, []access.Forward{}, []access.Widening{}
	// Require every host the cage reaches in each phase, and none other
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Access (-want +got):\n%s", diff)
	}
}

// The access names each secret and keeps its value to the proxy.
func TestSnapshotKeepsTheSecretsValuesOutOfTheAccess(t *testing.T) {
	h := homeWith(t, []config.Change{carrying(fixture.Host, fixture.Secret, fixture.HeaderSite)}, fixture.Secret+"="+fixture.TokenValue)

	data, err := json.Marshal(service.Load(h.files, h.logger()).Access(fixture.Now, nil, nil, nil))

	// Require the name without the value
	if err != nil || !strings.Contains(string(data), fixture.Secret) || strings.Contains(string(data), fixture.TokenValue) {
		t.Errorf("access = %s, %v, want %s named without its value", data, err, fixture.Secret)
	}
}

// The live view hands out the access of the files as they are right after a write.
func TestLiveListsAHostRightAfterItsWrite(t *testing.T) {
	h := homeWith(t, nil)
	live := service.NewLive(h.files, h.logger())
	h.allow(t, open(fixture.Host))

	got := live.Access(fixture.Now).Reach

	// Require the host just written
	if len(got) != 1+len(ownBuild()) || got[0].Host != fixture.Host {
		t.Errorf("Access = %v, want %s alone", got, fixture.Host)
	}
}

// A sign-in that is off stays out of what the proxy injects and of the access alike, beside a secret that goes.
func TestSnapshotLeavesASignInThatIsOffOutOfTheAccessAsOutOfTheProxy(t *testing.T) {
	host := config.Change{Name: fixture.Host, Ports: []int{fixture.Port}, Secrets: []config.Binding{
		{Name: fixture.Secret, Inject: []string{fixture.HeaderSite}},
		{Name: fixture.VerifiedSignIn, Inject: []string{fixture.HeaderSite}},
	}}
	h := homeWith(t, []config.Change{host}, fixture.Secret+"="+fixture.TokenValue)
	h.signIns(t, signIn(fixture.VerifiedSignIn, false, false))
	s := service.Load(h.files, h.logger())

	var proxied []string
	// Name every secret the proxy takes
	for _, secret := range s.Secrets(config.Run, fixture.Host) {
		proxied = append(proxied, secret.Name)
	}
	listed := s.Access(fixture.Now, nil, nil, nil).Reach[0].Secrets

	// Require the secret alone both ways
	if want := []string{fixture.Secret}; !cmp.Equal(want, proxied) || !cmp.Equal(want, listed) {
		t.Errorf("proxy takes %v, access lists %v, want %v both ways", proxied, listed, want)
	}
}

// The access lists every sign-in with how it runs, whether the home holds its grant, and what that grant may do as its
// token endpoint named it.
func TestSnapshotListsEverySignInWithWhatItsGrantMayDo(t *testing.T) {
	h := homeWith(t, nil)
	h.signIns(t, signIn(fixture.SignIn, true, false), signIn(fixture.VerifiedSignIn, false, true), signIn(fixture.Secret, false, false))
	held := map[string]grants.Held{fixture.SignIn: {Scopes: []string{"repo"}, Named: true}}

	got := service.Load(h.files, h.logger()).Access(fixture.Now, held, nil, nil).SignIns

	want := []access.SignIn{
		{Name: fixture.SignIn, StandIns: true, SignedIn: true, Scopes: []string{"repo"}, ScopesNamed: true},
		{Name: fixture.Secret},
		{Name: fixture.VerifiedSignIn, Passthrough: true},
	}
	// Require every sign-in in its mode, the one signed in with its scopes
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("SignIns (-want +got):\n%s", diff)
	}
}

// The live view reads the grants the home holds at every question.
func TestLiveListsTheScopesOfAGrantRightAfterItLands(t *testing.T) {
	h := homeWith(t, nil)
	h.signIns(t, signIn(fixture.SignIn, true, false))
	live := service.NewLive(h.files, h.logger())
	k, err := grants.Open(h.files.Grants, time.Now)
	// Stop when the grants fail to open
	if err != nil {
		t.Fatalf("Setup: Open = %v", err)
	}
	// Stop when the grant stays unkept
	if _, err := k.Grant(fixture.SignIn, grants.Exchange{}, grants.Answer{Media: "application/json", Body: []byte(`{"access_token": "` + fixture.ExchangedToken + `", "scope": "repo"}`)}); err != nil {
		t.Fatalf("Setup: Grant = %v", err)
	}

	got := live.Access(fixture.Now).SignIns

	want := []access.SignIn{{Name: fixture.SignIn, StandIns: true, SignedIn: true, Scopes: []string{"repo"}, ScopesNamed: true}}
	// Require the grant just landed
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("SignIns (-want +got):\n%s", diff)
	}
}

// The access lists every secret the proxy injects with the scopes each host named for it and since when, where one named
// any, a sign-in's binding left to the sign-ins.
func TestSnapshotListsTheScopesTheForgeNamedForEachSecret(t *testing.T) {
	h := homeWith(t, []config.Change{carrying(fixture.Host, fixture.Secret, fixture.HeaderSite), carrying(fixture.NewHost, fixture.OtherSecret, fixture.HeaderSite), carrying(fixture.NextHost, fixture.SignIn, fixture.HeaderSite)})
	h.signIns(t, signIn(fixture.SignIn, true, false))
	seen := []tokenscopes.Seen{{Name: fixture.Secret, Host: fixture.Host, Header: "repo, user", Since: fixture.Now}, {Name: fixture.Secret, Host: fixture.OtherHost, Header: "read", Since: fixture.Now}}

	got := service.Load(h.files, h.logger()).Access(fixture.Now, nil, seen, nil).Secrets

	want := []access.Secret{
		{Name: fixture.Secret, Kind: access.Classic, Host: fixture.Host, Scopes: []string{"repo", "user"}, Since: fixture.Now},
		{Name: fixture.Secret, Kind: access.Classic, Host: fixture.OtherHost, Scopes: []string{"read"}, Since: fixture.Now},
		{Name: fixture.OtherSecret},
	}
	// Require every secret, the one hosts named scopes for with each host's
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Secrets (-want +got):\n%s", diff)
	}
}

// The live view reads the scopes the host process noted at every question.
func TestLiveListsTheScopesRightAfterTheirNote(t *testing.T) {
	h := homeWith(t, []config.Change{carrying(fixture.Host, fixture.Secret, fixture.HeaderSite)})
	live := service.NewLive(h.files, h.logger())
	r, _ := tokenscopes.Open(h.files.Scopes, func() time.Time { return fixture.Now })
	// Stop when the note fails to write
	if err := r.Note(fixture.Secret, fixture.Host, "repo"); err != nil {
		t.Fatalf("Setup: Note = %v", err)
	}

	got := live.Access(fixture.Now).Secrets

	// Require the scopes just noted
	if want := []access.Secret{{Name: fixture.Secret, Kind: access.Classic, Host: fixture.Host, Scopes: []string{"repo"}, Since: fixture.Now}}; !cmp.Equal(want, got) {
		t.Errorf("Secrets = %v, want %v", got, want)
	}
}

// The access names each secret's kind of token and the rights it holds beyond what the features declare they need,
// read from whichever came later, the scopes a host named or the host's own read as the secret was stored, where a
// token whose rights stay out of reach names the page that lists them.
func TestSnapshotListsTheRightsEachSecretHolds(t *testing.T) {
	h := homeWith(t, []config.Change{carrying(fixture.Host, fixture.Secret, fixture.HeaderSite), carrying(fixture.NewHost, fixture.OtherSecret, fixture.HeaderSite), carrying(fixture.NextHost, fixture.NewSecret, fixture.HeaderSite)})
	// Declare the one right each secret's feature needs
	for _, name := range []string{fixture.Secret, fixture.OtherSecret, fixture.NewSecret} {
		h.needs(t, config.RightsSpec{Name: name, Need: []string{fixture.Right}, Read: fixture.RightsRead, Header: fixture.RightsHeader, Link: fixture.TokenSettings})
	}
	seen := []tokenscopes.Seen{{Name: fixture.Secret, Host: fixture.Host, Header: fixture.Right + ", " + fixture.OtherRight, Since: fixture.Now}, {Name: fixture.OtherSecret, Host: fixture.NewHost, Header: fixture.Right, Since: fixture.LongAgo}}
	read := map[string]rights.Rights{
		fixture.Secret:      {Kind: rights.FineGrained, Unknown: true, Link: fixture.TokenSettings, Read: fixture.LongAgo},
		fixture.OtherSecret: {Kind: rights.Classic, Rights: []string{fixture.Right, fixture.OtherRight}, Read: fixture.Now},
		fixture.NewSecret:   {Kind: rights.FineGrained, Unknown: true, Link: fixture.TokenSettings, Read: fixture.Now},
	}

	got := service.Load(h.files, h.logger()).Access(fixture.Now, nil, seen, read).Secrets

	want := []access.Secret{
		{Name: fixture.Secret, Kind: access.Classic, Host: fixture.Host, Scopes: []string{fixture.Right, fixture.OtherRight}, Since: fixture.Now, More: []string{fixture.OtherRight}, Declared: true},
		{Name: fixture.OtherSecret, Kind: access.Classic, Host: fixture.Host, Scopes: []string{fixture.Right, fixture.OtherRight}, Since: fixture.Now, More: []string{fixture.OtherRight}, Declared: true},
		{Name: fixture.NewSecret, Kind: access.FineGrained, Link: fixture.TokenSettings, Declared: true},
	}
	// Require each secret's kind, rights and the ones beyond its need, as the later read names them
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Secrets (-want +got):\n%s", diff)
	}
}

// The live view reads the rights the host read as each secret was stored.
func TestLiveListsTheRightsTheHostRead(t *testing.T) {
	h := homeWith(t, []config.Change{carrying(fixture.Host, fixture.Secret, fixture.HeaderSite)})
	live := service.NewLive(h.files, h.logger())
	// Stop when the read fails to write
	if err := rights.Keep(h.files.Rights, fixture.Secret, rights.Rights{Kind: rights.FineGrained, Unknown: true, Link: fixture.TokenSettings, Read: fixture.Now}); err != nil {
		t.Fatalf("Setup: Keep = %v", err)
	}

	got := live.Access(fixture.Now).Secrets

	// Require the rights just read
	if want := []access.Secret{{Name: fixture.Secret, Kind: access.FineGrained, Link: fixture.TokenSettings}}; !cmp.Equal(want, got) {
		t.Errorf("Secrets = %v, want %v", got, want)
	}
}

// The access names when each secret ends: as the home names it, or else as the host's read of its rights found it,
// and leaves it empty where neither names an end.
func TestSnapshotDatesEachSecret(t *testing.T) {
	h := homeWith(t, []config.Change{carrying(fixture.Host, fixture.Secret, fixture.HeaderSite), carrying(fixture.NewHost, fixture.OtherSecret, fixture.HeaderSite), carrying(fixture.NextHost, fixture.NewSecret, fixture.HeaderSite)})
	h.ends(t, fixture.Secret, fixture.InAnHourText)
	read := map[string]rights.Rights{
		fixture.Secret:      {Kind: rights.FineGrained, Unknown: true, Expires: fixture.InTwoHours, Read: fixture.Now},
		fixture.OtherSecret: {Kind: rights.FineGrained, Unknown: true, Expires: fixture.InTwoHours, Read: fixture.Now},
	}

	got := service.Load(h.files, h.logger()).Access(fixture.Now, nil, nil, read).Secrets

	want := []access.Secret{
		{Name: fixture.Secret, Kind: access.FineGrained, Expires: fixture.InAnHourText},
		{Name: fixture.OtherSecret, Kind: access.FineGrained, Expires: fixture.InTwoHoursText},
		{Name: fixture.NewSecret},
	}
	// Require the home's end first, the read's in its place, and none where neither names one
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Secrets (-want +got):\n%s", diff)
	}
}

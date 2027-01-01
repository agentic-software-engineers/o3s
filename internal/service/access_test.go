package service_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/access"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/service"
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

	got := service.Load(h.files, h.logger()).Access(fixture.Now)

	want := access.Access{Reach: []access.Reach{
		{Phase: config.Run, Host: fixture.Host, Ports: []int{fixture.Port}, Secrets: []string{fixture.Secret}, Until: fixture.FarAheadText, NeededBy: []string{"user"}},
		{Phase: config.Run, Host: fixture.NextHost, Ports: []int{fixture.Port}, NeededBy: []string{"user"}},
		{Phase: config.Run, Host: fixture.OtherHost, Ports: []int{config.TokenPort}, NeededBy: []string{"user"}},
		{Phase: config.Run, Host: fixture.ThirdHost, Ports: []int{config.TokenPort}, NeededBy: []string{"user"}},
		{Phase: config.Build, Host: fixture.Host, Ports: []int{fixture.Port}, Until: fixture.FarAheadText, NeededBy: []string{"user"}},
	}}
	want.Reach = append(want.Reach, ownBuild()...)
	// Require every host the cage reaches in each phase, and none other
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Access (-want +got):\n%s", diff)
	}
}

// The access names each secret and keeps its value to the proxy.
func TestSnapshotKeepsTheSecretsValuesOutOfTheAccess(t *testing.T) {
	h := homeWith(t, []config.Change{carrying(fixture.Host, fixture.Secret, fixture.HeaderSite)}, fixture.Secret+"="+fixture.TokenValue)

	data, err := json.Marshal(service.Load(h.files, h.logger()).Access(fixture.Now))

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
	listed := s.Access(fixture.Now).Reach[0].Secrets

	// Require the secret alone both ways
	if want := []string{fixture.Secret}; !cmp.Equal(want, proxied) || !cmp.Equal(want, listed) {
		t.Errorf("proxy takes %v, access lists %v, want %v both ways", proxied, listed, want)
	}
}

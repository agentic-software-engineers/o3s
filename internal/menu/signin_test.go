package menu

import (
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// aSignInHome is a home whose host binds a secret, a sign-in with stand-ins and one whose tool checks its tokens.
func aSignInHome() Home {
	h := aHome
	h.Hosts = []config.Host{{Name: fixture.Host, Ports: []int{fixture.Port}, Secrets: []config.Binding{
		{Name: fixture.SignIn, Inject: []string{"header"}},
		{Name: fixture.VerifiedSignIn, Inject: []string{"header"}},
	}, NeededBy: config.NeededBy{Run: []string{"user"}}}}
	h.Secrets = []Secret{{Name: fixture.OtherSecret, Set: true}}
	h.SignIns = []SignIn{{Name: fixture.SignIn, StandIns: true, SignedIn: true}, {Name: fixture.VerifiedSignIn}}
	return h
}

// A sign-in shows by one state: passing its tokens through, off where its tool checks them, and signed in or not.
func TestASignInShowsByItsState(t *testing.T) {
	tests := map[string]struct {
		s    SignIn
		want status.Word
	}{
		"signed in":            {SignIn{StandIns: true, SignedIn: true}, status.SignedIn},
		"not signed in":        {SignIn{StandIns: true}, status.NotSignedIn},
		"passing":              {SignIn{StandIns: true, Passthrough: true, SignedIn: true}, status.Passthrough},
		"verified and passing": {SignIn{Passthrough: true}, status.Passthrough},
		"verified":             {SignIn{SignedIn: true}, status.Off},
	}
	// Check every sign-in
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got := tt.s.State()

			// Require the one state the sign-in is in
			if got != tt.want {
				t.Errorf("State() = %q, want %q", got, tt.want)
			}
		})
	}
}

// The firewall's secrets show a sign-in's state in place of a value, and the host that binds only sign-ins waits for
// no value.
func TestTheFirewallShowsASignInByItsState(t *testing.T) {
	q, _ := Next(aSignInHome(), Answers{}.With("do", []string{"firewall"}))

	var states []status.Word
	// Take the state of every binding
	for _, o := range q.Tabs[1].Options {
		states = append(states, o.Columns[0].State)
	}
	// Require each sign-in's state
	if diff := cmp.Diff([]status.Word{status.SignedIn, status.Off}, states); diff != "" {
		t.Errorf("binding states (-want +got):\n%s", diff)
	}
	// Require the host that binds sign-ins alone to show no value's state
	if got := q.Tabs[0].Options[1].Columns[2].State; got != "" {
		t.Errorf("host's secrets = %q, want no value's state", got)
	}
}

// A sign-in's detail offers passthrough or protection, the one its state lacks, and no value to set.
func TestASignInsDetailOffersPassthroughOrProtection(t *testing.T) {
	passing := aSignInHome()
	passing.SignIns[0].Passthrough = true
	tests := map[string]struct {
		h    Home
		want string
	}{
		"protected": {aSignInHome(), passthrough},
		"passing":   {passing, protect},
	}
	// Open the sign-in's detail in every home
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			asked, _ := walk(t, tt.h, []string{"credential"}, []string{"Secrets", fixture.SignIn}, []string{back})

			got := asked[2].Options
			// Require the one action, no value to set, and Back last
			if len(got) != 2 || got[0].Value != tt.want || slices.ContainsFunc(got, func(o Option) bool { return o.Value == setValue }) {
				t.Errorf("actions = %v, want %s and back", got, tt.want)
			}
		})
	}
}

// A sign-in under passthrough says in its detail that its real tokens live in the cage.
func TestASignInUnderPassthroughSaysWhereItsTokensLive(t *testing.T) {
	h := aSignInHome()
	h.SignIns[0].Passthrough = true

	asked, _ := walk(t, h, []string{"firewall"}, []string{"Secrets", signInPick(fixture.SignIn, fixture.Host)}, []string{back})

	// Require the fact that names where the tokens live
	if !slices.Contains(asked[2].Facts, Fact{Label: "Tokens", Value: inTheCage}) {
		t.Errorf("facts = %v, want the tokens in the cage", asked[2].Facts)
	}
}

// Every sign-in dialog ends in its command, from the firewall's secrets and from the secret view, once confirmed.
func TestEverySignInDialogEndsInItsCommand(t *testing.T) {
	passing := aSignInHome()
	passing.SignIns[0].Passthrough = true

	dialogs{
		{
			"passthrough from the firewall's secrets",
			[][]string{{"firewall"}, {"Secrets", signInPick(fixture.SignIn, fixture.Host)}, {passthrough}, {yes}},
			[]string{"do", "view", "action", ReviewKey},
			[]Command{{Args: []string{"secret", "passthrough", fixture.SignIn, "--yes"}}},
		},
		{
			"passthrough declined",
			[][]string{{"firewall"}, {"Secrets", signInPick(fixture.SignIn, fixture.Host)}, {passthrough}, {back}},
			[]string{"do", "view", "action", ReviewKey},
			nil,
		},
		{
			"passthrough from the secret view",
			[][]string{{"credential"}, {"Secrets", fixture.VerifiedSignIn}, {passthrough}, {yes}},
			[]string{"do", "view", "action", ReviewKey},
			[]Command{{Args: []string{"secret", "passthrough", fixture.VerifiedSignIn, "--yes"}}},
		},
	}.check(t, aSignInHome())
	dialogs{
		{
			"protection from the firewall's secrets",
			[][]string{{"firewall"}, {"Secrets", signInPick(fixture.SignIn, fixture.Host)}, {protect}, {yes}},
			[]string{"do", "view", "action", ReviewKey},
			[]Command{{Args: []string{"secret", "protect", fixture.SignIn}}},
		},
	}.check(t, passing)
}

// The credential view's secrets tab lists every sign-in by its state beside the secrets.
func TestTheSecretViewShowsEverySignIn(t *testing.T) {
	q, _ := Next(aSignInHome(), Answers{}.With("do", []string{"credential"}))

	var got []string
	// Take the name of every row past the action rows
	for _, o := range q.Tabs[0].Options {
		// Leave the rows that add or encrypt a secret aside
		if o.Value == add || o.Value == encrypt {
			continue
		}
		got = append(got, o.Value)
	}
	// Require the secret and both sign-ins
	if diff := cmp.Diff([]string{fixture.OtherSecret, fixture.SignIn, fixture.VerifiedSignIn}, got); diff != "" {
		t.Errorf("secret view rows (-want +got):\n%s", diff)
	}
}

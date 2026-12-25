package menu

import (
	"slices"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// aKeyHome is a home that binds the fixture's key to its host and to commit signing, held by an agent, beside an
// age key.
func aKeyHome() Home {
	h := aHome
	h.Keys = []BoundKey{
		{Name: fixture.Key, Kind: config.KeySSH, Fingerprint: fixture.Fingerprint, Destinations: []string{fixture.SSHHost}, Namespaces: []string{fixture.Namespace}, Agent: status.Ready},
		{Name: fixture.AgeKey, Kind: config.KeyAge, Agent: status.Unknown},
	}
	return h
}

// Every key dialog ends in the command lines the CLI runs for it.
func TestEveryKeyDialogEndsInItsCommand(t *testing.T) {
	dialogs{
		{
			"a new key bound to two hosts and commit signing",
			[][]string{{"credential"}, {"Keys", add}, {fixture.Key}, {fixture.SSHHost + " " + fixture.OtherSSHHost}, {yes}, {yes}},
			[]string{"do", "view", "keyName", "destinations", "sign", ReviewKey},
			[]Command{{Args: []string{"key", "add", fixture.Key, "--host", fixture.SSHHost, "--host", fixture.OtherSSHHost, "--sign", fixture.Namespace}}},
		},
		{
			"a new key that signs alone",
			[][]string{{"credential"}, {"Keys", add}, {fixture.Fingerprint}, {""}, {yes}, {yes}},
			[]string{"do", "view", "keyName", "destinations", "sign", ReviewKey},
			[]Command{{Args: []string{"key", "add", fixture.Fingerprint, "--sign", fixture.Namespace}}},
		},
		{
			"a window toward a host",
			[][]string{{"credential"}, {"Keys", fixture.Key}, {openWindow}, {toHost + fixture.SSHHost}, {"1h"}, {yes}},
			[]string{"do", "view", "action", "target", "for", ReviewKey},
			[]Command{{Args: []string{"key", "open", fixture.Key, "--host", fixture.SSHHost, "--for", "1h"}}},
		},
		{
			"a window in a namespace",
			[][]string{{"credential"}, {"Keys", fixture.Key}, {openWindow}, {inSpace + fixture.Namespace}, {"15m"}, {yes}},
			[]string{"do", "view", "action", "target", "for", ReviewKey},
			[]Command{{Args: []string{"key", "open", fixture.Key, "--sign", fixture.Namespace, "--for", "15m"}}},
		},
		{
			"removing a key",
			[][]string{{"credential"}, {"Keys", fixture.Key}, {remove}, {yes}},
			[]string{"do", "view", "action", ReviewKey},
			[]Command{{Args: []string{"key", "rm", fixture.Key, "--yes"}}},
		},
		{
			"removing an age key",
			[][]string{{"credential"}, {"Keys", fixture.AgeKey}, {remove}, {yes}},
			[]string{"do", "view", "action", ReviewKey},
			[]Command{{Args: []string{"key", "rm", fixture.AgeKey, "--yes"}}},
		},
	}.check(t, aKeyHome())
}

// An SSH key's detail names the fingerprint the binding takes the key by.
func TestAKeysDetailNamesItsFingerprint(t *testing.T) {
	asked, _ := walk(t, aKeyHome(), []string{"credential"}, []string{"Keys", fixture.Key}, []string{back})

	// Require the fingerprint among the facts
	if !slices.Contains(asked[2].Facts, Fact{Label: "Fingerprint", Value: fixture.Fingerprint}) {
		t.Errorf("facts = %v, want the fingerprint %s", asked[2].Facts, fixture.Fingerprint)
	}
}

// An age key's detail names its kind and offers no window, which SSH keys alone open.
func TestAnAgeKeyOffersNoWindow(t *testing.T) {
	asked, _ := walk(t, aKeyHome(), []string{"credential"}, []string{"Keys", fixture.AgeKey}, []string{back})

	got := asked[2]
	// Require removal and Back alone
	if values := optionValues(got.Options); !cmp.Equal([]string{remove, back}, values) {
		t.Errorf("actions = %v, want remove and back", values)
	}
	// Require the kind among the facts
	if !slices.Contains(got.Facts, Fact{Label: "Kind", Value: string(config.KeyAge)}) {
		t.Errorf("facts = %v, want the kind age", got.Facts)
	}
}

// optionValues lists the value of each option.
func optionValues(opts []Option) []string {
	out := make([]string, len(opts))
	// Take every option's value
	for i, o := range opts {
		out[i] = o.Value
	}
	return out
}

// A key's row shows its kind, whether an agent holds it, its destinations and namespaces, and each open window with its end.
func TestAKeysRowShowsItsWindows(t *testing.T) {
	k := aKeyHome().Keys[0]
	k.Open = []KeyWindow{{Target: fixture.Namespace, Until: fixture.Now.Add(time.Hour)}}

	got := Plain(KeyRow(k, fixture.Now))

	want := []string{string(config.KeySSH), string(status.Ready), fixture.SSHHost, fixture.Namespace, fixture.Namespace + " until " + config.ClosesAt(fixture.InAnHourText, fixture.Now)}
	// Report a row other than the key's
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("KeyRow (-want +got):\n%s", diff)
	}
}

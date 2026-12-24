package menu

import (
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// aKeyHome is a home that binds the fixture's key to its host and to commit signing, held by an agent.
func aKeyHome() Home {
	h := aHome
	h.Keys = []BoundKey{{Name: fixture.Key, Destinations: []string{fixture.SSHHost}, Namespaces: []string{fixture.Namespace}, Agent: status.Ready}}
	return h
}

// Every key dialog ends in the command lines the CLI runs for it.
func TestEveryKeyDialogEndsInItsCommand(t *testing.T) {
	dialogs{
		{
			"a new key bound to two hosts and commit signing",
			[][]string{{"key"}, {"Keys", add}, {fixture.Key}, {fixture.SSHHost + " " + fixture.OtherSSHHost}, {yes}, {yes}},
			[]string{"do", "view", "keyName", "destinations", "sign", ReviewKey},
			[]Command{{Args: []string{"key", "add", fixture.Key, "--host", fixture.SSHHost, "--host", fixture.OtherSSHHost, "--sign", fixture.Namespace}}},
		},
		{
			"a new key that signs alone",
			[][]string{{"key"}, {"Keys", add}, {fixture.Fingerprint}, {""}, {yes}, {yes}},
			[]string{"do", "view", "keyName", "destinations", "sign", ReviewKey},
			[]Command{{Args: []string{"key", "add", fixture.Fingerprint, "--sign", fixture.Namespace}}},
		},
		{
			"a window toward a host",
			[][]string{{"key"}, {"Keys", fixture.Key}, {openWindow}, {toHost + fixture.SSHHost}, {"1h"}, {yes}},
			[]string{"do", "view", "action", "target", "for", ReviewKey},
			[]Command{{Args: []string{"key", "open", fixture.Key, "--host", fixture.SSHHost, "--for", "1h"}}},
		},
		{
			"a window in a namespace",
			[][]string{{"key"}, {"Keys", fixture.Key}, {openWindow}, {inSpace + fixture.Namespace}, {"15m"}, {yes}},
			[]string{"do", "view", "action", "target", "for", ReviewKey},
			[]Command{{Args: []string{"key", "open", fixture.Key, "--sign", fixture.Namespace, "--for", "15m"}}},
		},
		{
			"removing a key",
			[][]string{{"key"}, {"Keys", fixture.Key}, {remove}, {yes}},
			[]string{"do", "view", "action", ReviewKey},
			[]Command{{Args: []string{"key", "rm", fixture.Key, "--yes"}}},
		},
	}.check(t, aKeyHome())
}

// A key's row shows whether an agent holds it, its destinations and namespaces, and each open window with its end.
func TestAKeysRowShowsItsWindows(t *testing.T) {
	k := aKeyHome().Keys[0]
	k.Open = []KeyWindow{{Target: fixture.Namespace, Until: fixture.Now.Add(time.Hour)}}

	got := Plain(KeyRow(k, fixture.Now))

	want := []string{string(status.Ready), fixture.SSHHost, fixture.Namespace, fixture.Namespace + " until " + config.ClosesAt(fixture.InAnHourText, fixture.Now)}
	// Report a row other than the key's
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("KeyRow (-want +got):\n%s", diff)
	}
}

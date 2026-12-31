package config_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// A new key joins the home with its destinations and namespaces, and reports itself as new.
func TestBindKeyAddsANewKey(t *testing.T) {
	var c config.Config

	added, err := c.BindKey(config.KeyBinding{Name: fixture.Key, Kind: config.KeySSH, Fingerprint: fixture.Fingerprint, Destinations: []string{fixture.SSHHost}, Namespaces: []string{fixture.Namespace}})

	// Stop when the key is turned away
	if err != nil || !added {
		t.Fatalf("BindKey() = %v, %v, want true, nil", added, err)
	}
	want := []config.Key{{Name: fixture.Key, Kind: config.KeySSH, Fingerprint: fixture.Fingerprint, Destinations: []string{fixture.SSHHost}, Namespaces: []string{fixture.Namespace}}}
	// Require the key bound as asked
	if diff := cmp.Diff(want, c.Keys); diff != "" {
		t.Errorf("keys (-want +got):\n%s", diff)
	}
}

// Binding a known key again widens its destinations and namespaces, each listed once and sorted.
func TestBindKeyWidensAKnownKey(t *testing.T) {
	c := config.Config{Keys: []config.Key{{Name: fixture.Key, Kind: config.KeySSH, Fingerprint: fixture.Fingerprint, Destinations: []string{fixture.SSHHost}}}}

	added, err := c.BindKey(config.KeyBinding{Name: fixture.Key, Kind: config.KeySSH, Fingerprint: fixture.Fingerprint, Destinations: []string{fixture.SSHHost, fixture.OtherSSHHost}, Namespaces: []string{fixture.Namespace}})

	// Stop when the binding is turned away
	if err != nil || added {
		t.Fatalf("BindKey() = %v, %v, want false, nil", added, err)
	}
	want := []config.Key{{Name: fixture.Key, Kind: config.KeySSH, Fingerprint: fixture.Fingerprint, Destinations: []string{fixture.OtherSSHHost, fixture.SSHHost}, Namespaces: []string{fixture.Namespace}}}
	// Require the wider binding
	if diff := cmp.Diff(want, c.Keys); diff != "" {
		t.Errorf("keys (-want +got):\n%s", diff)
	}
}

// A binding that names no key, binds the key to nothing, or names a destination or namespace in another form is
// turned away and leaves the keys as they were.
func TestBindKeyTurnsAwayABrokenBinding(t *testing.T) {
	cases := map[string]config.KeyBinding{
		"no name":                {Kind: config.KeySSH, Fingerprint: fixture.Fingerprint, Destinations: []string{fixture.SSHHost}},
		"no fingerprint":         {Name: fixture.Key, Kind: config.KeySSH, Destinations: []string{fixture.SSHHost}},
		"a comment as print":     {Name: fixture.Key, Kind: config.KeySSH, Fingerprint: fixture.Key, Destinations: []string{fixture.SSHHost}},
		"an age key with print":  {Name: fixture.AgeKey, Kind: config.KeyAge, Fingerprint: fixture.Fingerprint},
		"a user without a host":  {Name: fixture.Key, Kind: config.KeySSH, Fingerprint: fixture.Fingerprint, Destinations: []string{fixture.SSHUser + "@"}},
		"a host without a user":  {Name: fixture.Key, Kind: config.KeySSH, Fingerprint: fixture.Fingerprint, Destinations: []string{"@" + fixture.SSHHost}},
		"a user with a space":    {Name: fixture.Key, Kind: config.KeySSH, Fingerprint: fixture.Fingerprint, Destinations: []string{"a b@" + fixture.SSHHost}},
		"no kind":                {Name: fixture.Key, Fingerprint: fixture.Fingerprint, Destinations: []string{fixture.SSHHost}},
		"another kind":           {Name: fixture.Key, Kind: "gpg", Fingerprint: fixture.Fingerprint, Destinations: []string{fixture.SSHHost}},
		"bound to nothing":       {Name: fixture.Key, Kind: config.KeySSH, Fingerprint: fixture.Fingerprint},
		"an age key with a host": {Name: fixture.AgeKey, Kind: config.KeyAge, Destinations: []string{fixture.SSHHost}},
		"an age key that signs":  {Name: fixture.AgeKey, Kind: config.KeyAge, Namespaces: []string{fixture.Namespace}},
		"a wildcard":             {Name: fixture.Key, Kind: config.KeySSH, Fingerprint: fixture.Fingerprint, Destinations: []string{fixture.OtherWildcard}},
		"a port past range":      {Name: fixture.Key, Kind: config.KeySSH, Fingerprint: fixture.Fingerprint, Destinations: []string{fixture.SSHHost + ":70000"}},
		"an uppercase host":      {Name: fixture.Key, Kind: config.KeySSH, Fingerprint: fixture.Fingerprint, Destinations: []string{"Remote.example"}},
		"a namespace w/ space":   {Name: fixture.Key, Kind: config.KeySSH, Fingerprint: fixture.Fingerprint, Namespaces: []string{"git commits"}},
		"an empty namespace":     {Name: fixture.Key, Kind: config.KeySSH, Fingerprint: fixture.Fingerprint, Namespaces: []string{""}},
	}
	// Check every broken binding
	for name, b := range cases {
		var c config.Config

		_, err := c.BindKey(b)

		// Require the error that marks a broken rule and no key bound
		if !errors.Is(err, config.ErrInvalid) || len(c.Keys) != 0 {
			t.Errorf("%s: BindKey() = %v, keys %v, want ErrInvalid and none", name, err, c.Keys)
		}
	}
}

// An age key joins the home by its name alone.
func TestBindKeyAddsAnAgeKey(t *testing.T) {
	var c config.Config

	added, err := c.BindKey(config.KeyBinding{Name: fixture.AgeKey, Kind: config.KeyAge})

	want := []config.Key{{Name: fixture.AgeKey, Kind: config.KeyAge}}
	// Require the age key bound as asked
	if err != nil || !added || !cmp.Equal(want, c.Keys) {
		t.Errorf("BindKey() = %v, %v, keys %v, want true, nil and %v", added, err, c.Keys, want)
	}
}

// malformedFingerprints are fingerprints that miss the form SHA256: followed by the 43 base64 characters of a
// 32-byte digest.
var malformedFingerprints = map[string]string{
	"a print without its digest": "SHA256:",
	"a print one short":          fixture.Fingerprint[:len(fixture.Fingerprint)-1],
	"a print one long":           fixture.Fingerprint + "A",
	"a print in url base64":      fixture.Fingerprint[:len(fixture.Fingerprint)-1] + "-",
	"a print in lower case":      "sha256:" + strings.TrimPrefix(fixture.Fingerprint, "SHA256:"),
	"a print with a line break":  fixture.Fingerprint[:len(fixture.Fingerprint)-1] + "\n",
	"a print in hex":             "SHA256:" + strings.Repeat("0a", 32),
	"a print with stray bits":    fixture.Fingerprint[:len(fixture.Fingerprint)-1] + "Z",
}

// A binding whose fingerprint misses the form SHA256: followed by the 43 base64 characters of a 32-byte digest is
// turned away and leaves the keys as they were.
func TestBindKeyTurnsAwayAMalformedFingerprint(t *testing.T) {
	// Check every malformed fingerprint
	for name, fp := range malformedFingerprints {
		var c config.Config

		_, err := c.BindKey(config.KeyBinding{Name: fixture.Key, Kind: config.KeySSH, Fingerprint: fp, Namespaces: []string{fixture.Namespace}})

		// Require the error that marks a broken rule and no key bound
		if !errors.Is(err, config.ErrInvalid) || len(c.Keys) != 0 {
			t.Errorf("%s: BindKey() = %v, keys %v, want ErrInvalid and none", name, err, c.Keys)
		}
	}
}

// A settings file that binds a key by a malformed fingerprint is malformed.
func TestParseTurnsAwayAMalformedFingerprint(t *testing.T) {
	// Check every malformed fingerprint in a file of its own
	for name, fp := range malformedFingerprints {
		data, _ := json.Marshal(map[string]any{"hosts": []any{}, "stores": []any{}, "keys": []any{map[string]any{"name": fixture.Key, "kind": "ssh", "fingerprint": fp, "namespaces": []string{fixture.Namespace}}}})

		_, err := config.Parse(data)

		// Require the error that marks a broken entry
		if !errors.Is(err, config.ErrMalformed) {
			t.Errorf("%s: Parse() = %v, want ErrMalformed", name, err)
		}
	}
}

// A binding of another kind than the key the home holds under the name is turned away and leaves the key as it was.
func TestBindKeyKeepsAKeyToItsKind(t *testing.T) {
	keys := []config.Key{{Name: fixture.AgeKey, Kind: config.KeyAge}, {Name: fixture.Key, Kind: config.KeySSH, Fingerprint: fixture.Fingerprint, Namespaces: []string{fixture.Namespace}}}
	cases := map[string]config.KeyBinding{
		"a host for an age key":   {Name: fixture.AgeKey, Kind: config.KeySSH, Fingerprint: fixture.Fingerprint, Destinations: []string{fixture.SSHHost}},
		"an ssh key bound as age": {Name: fixture.Key, Kind: config.KeyAge},
	}
	// Check every binding of the other kind
	for name, b := range cases {
		c := config.Config{Keys: slices.Clone(keys)}

		_, err := c.BindKey(b)

		// Require the error that marks a broken rule and the keys as they were
		if !errors.Is(err, config.ErrInvalid) || !cmp.Equal(keys, c.Keys) {
			t.Errorf("%s: BindKey() = %v, keys %v, want ErrInvalid and %v", name, err, c.Keys, keys)
		}
	}
}

// A key binds once: a new name for a key bound already, or another key under a bound name, is turned away and leaves
// the keys as they were, while the bound name widens with its own fingerprint or none.
func TestBindKeyKeepsEachKeyToOneName(t *testing.T) {
	keys := []config.Key{{Name: fixture.Key, Kind: config.KeySSH, Fingerprint: fixture.Fingerprint, Namespaces: []string{fixture.Namespace}}}
	cases := map[string]config.KeyBinding{
		"the key under a new name": {Name: fixture.OtherFingerprint, Kind: config.KeySSH, Fingerprint: fixture.Fingerprint, Namespaces: []string{fixture.Namespace}},
		"another key under a name": {Name: fixture.Key, Kind: config.KeySSH, Fingerprint: fixture.OtherFingerprint, Destinations: []string{fixture.SSHHost}},
	}
	// Check every binding that names a key twice
	for name, b := range cases {
		c := config.Config{Keys: slices.Clone(keys)}

		_, err := c.BindKey(b)

		// Require the error that marks a broken rule and the keys as they were
		if !errors.Is(err, config.ErrInvalid) || !cmp.Equal(keys, c.Keys) {
			t.Errorf("%s: BindKey() = %v, keys %v, want ErrInvalid and %v", name, err, c.Keys, keys)
		}
	}
	c := config.Config{Keys: slices.Clone(keys)}

	_, err := c.BindKey(config.KeyBinding{Name: fixture.Key, Kind: config.KeySSH, Destinations: []string{fixture.SSHHost}})

	// Require the bound name widened under its own fingerprint
	if err != nil || c.Keys[0].Fingerprint != fixture.Fingerprint || !slices.Equal(c.Keys[0].Destinations, []string{fixture.SSHHost}) {
		t.Errorf("BindKey() = %v, keys %v, want the key widened toward %s", err, c.Keys, fixture.SSHHost)
	}
}

// A destination takes a host, an address, or either with its port, each with the user it logs in as or without.
func TestCheckDestinationTakesAHostWithItsPort(t *testing.T) {
	// Check every form a destination takes
	for _, d := range []string{fixture.SSHHost, fixture.SSHHost + ":2222", fixture.Address, "[" + fixture.Address + "]:2222", "::1", fixture.UserDestination, fixture.UserDestination + ":2222"} {
		err := config.CheckDestination(d)

		// Report a form turned away
		if err != nil {
			t.Errorf("CheckDestination(%q) = %v, want nil", d, err)
		}
	}
}

// Unbinding a key takes it off the home, and an unknown key is turned away.
func TestUnbindKeyTakesTheKeyOff(t *testing.T) {
	c := config.Config{Keys: []config.Key{{Name: fixture.Key, Kind: config.KeySSH, Fingerprint: fixture.Fingerprint, Namespaces: []string{fixture.Namespace}}, {Name: fixture.OtherFingerprint, Kind: config.KeySSH, Fingerprint: fixture.OtherFingerprint, Destinations: []string{fixture.SSHHost}}}}

	err := c.UnbindKey(fixture.Key)
	again := c.UnbindKey(fixture.Key)

	// Require the other key alone to stay, and the second unbind turned away
	if err != nil || !errors.Is(again, config.ErrUnknownKey) || len(c.Keys) != 1 || c.Keys[0].Name != fixture.OtherFingerprint {
		t.Errorf("UnbindKey() = %v, then %v, keys %v, want nil, ErrUnknownKey and the other key", err, again, c.Keys)
	}
}

// A settings file that lists a name or a key twice, a key bound to nothing, or a key without its kind or fingerprint
// is malformed.
func TestParseTurnsAwayABrokenKey(t *testing.T) {
	cases := map[string]string{
		"listed twice":     `{"hosts":[],"stores":[],"keys":[{"name":"` + fixture.Key + `","kind":"ssh","fingerprint":"` + fixture.Fingerprint + `","namespaces":["git"]},{"name":"` + fixture.Key + `","kind":"ssh","fingerprint":"` + fixture.OtherFingerprint + `","namespaces":["git"]}]}`,
		"bound to nothing": `{"hosts":[],"stores":[],"keys":[{"name":"` + fixture.Key + `","kind":"ssh","fingerprint":"` + fixture.Fingerprint + `"}]}`,
		"without a kind":   `{"hosts":[],"stores":[],"keys":[{"name":"` + fixture.Key + `","fingerprint":"` + fixture.Fingerprint + `","namespaces":["git"]}]}`,
		"without a print":  `{"hosts":[],"stores":[],"keys":[{"name":"` + fixture.Key + `","kind":"ssh","namespaces":["git"]}]}`,
		"one key twice":    `{"hosts":[],"stores":[],"keys":[{"name":"` + fixture.Key + `","kind":"ssh","fingerprint":"` + fixture.Fingerprint + `","namespaces":["git"]},{"name":"` + fixture.OtherFingerprint + `","kind":"ssh","fingerprint":"` + fixture.Fingerprint + `","namespaces":["git"]}]}`,
	}
	// Check every broken file
	for name, data := range cases {
		_, err := config.Parse([]byte(data))

		// Require the error that marks a broken entry
		if !errors.Is(err, config.ErrMalformed) {
			t.Errorf("%s: Parse() = %v, want ErrMalformed", name, err)
		}
	}
}

// A login takes the destination that names its user first, and a bare host, which allows any user, after it.
func TestDestinationTakesTheOneNamingTheUserFirst(t *testing.T) {
	anyHost := func(string) bool { return true }
	both := config.Key{Destinations: []string{fixture.SSHHost, fixture.UserDestination}}
	named := config.Key{Destinations: []string{fixture.UserDestination}}

	asUser, userOK := both.Destination(fixture.SSHUser, anyHost)
	asOther, otherOK := both.Destination(fixture.OtherSSHUser, anyHost)
	_, namedOK := named.Destination(fixture.OtherSSHUser, anyHost)

	// Require the named destination for its user, the bare host for another, and nothing where only the named one stands
	if asUser != fixture.UserDestination || !userOK || asOther != fixture.SSHHost || !otherOK || namedOK {
		t.Errorf("Destination() = %q %v, %q %v, %v, want %q, %q and nothing", asUser, userOK, asOther, otherOK, namedOK, fixture.UserDestination, fixture.SSHHost)
	}
}

// A destination is looked up by its host with SSH's own port where it names none, and without its user.
func TestAddressTakesSSHsPortAndDropsTheUser(t *testing.T) {
	tests := map[string]string{
		fixture.SSHHost:                   fixture.SSHHost + ":22",
		fixture.SSHHost + ":2222":         fixture.SSHHost + ":2222",
		fixture.UserDestination:           fixture.SSHHost + ":22",
		fixture.UserDestination + ":2222": fixture.SSHHost + ":2222",
	}
	// Read every destination's address
	for d, want := range tests {
		// Report an address that differs
		if got := config.Address(d); got != want {
			t.Errorf("Address(%q) = %q, want %q", d, got, want)
		}
	}
}

// An SSH key reaches a host and port as a user where one of its destinations names them, and an age key reaches none.
func TestReachesNamesTheLoginsAKeyMakes(t *testing.T) {
	key := config.Key{Kind: config.KeySSH, Destinations: []string{fixture.UserDestination, fixture.OtherSSHHost + ":2222"}}
	tests := []struct {
		key  config.Key
		user string
		host string
		port int
		want bool
	}{
		{key, fixture.SSHUser, fixture.SSHHost, 22, true},
		{key, fixture.OtherSSHUser, fixture.SSHHost, 22, false},
		{key, fixture.SSHUser, fixture.SSHHost, 2222, false},
		{key, fixture.OtherSSHUser, fixture.OtherSSHHost, 2222, true},
		{key, fixture.SSHUser, fixture.OtherSSHHost, 22, false},
		{config.Key{Kind: config.KeyAge, Destinations: []string{fixture.SSHHost}}, fixture.SSHUser, fixture.SSHHost, 22, false},
	}
	// Check every login
	for _, tt := range tests {
		// Report a login read the other way
		if got := tt.key.Reaches(tt.user, tt.host, tt.port); got != tt.want {
			t.Errorf("%v.Reaches(%q, %q, %d) = %v, want %v", tt.key.Destinations, tt.user, tt.host, tt.port, got, tt.want)
		}
	}
}

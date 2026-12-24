package config_test

import (
	"errors"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// A new key joins the home with its destinations and namespaces, and reports itself as new.
func TestBindKeyAddsANewKey(t *testing.T) {
	var c config.Config

	added, err := c.BindKey(config.Binding{Name: fixture.Key, Destinations: []string{fixture.SSHHost}, Namespaces: []string{fixture.Namespace}})

	// Stop when the key is turned away
	if err != nil || !added {
		t.Fatalf("BindKey() = %v, %v, want true, nil", added, err)
	}
	want := []config.Key{{Name: fixture.Key, Destinations: []string{fixture.SSHHost}, Namespaces: []string{fixture.Namespace}}}
	// Require the key bound as asked
	if diff := cmp.Diff(want, c.Keys); diff != "" {
		t.Errorf("keys (-want +got):\n%s", diff)
	}
}

// Binding a known key again widens its destinations and namespaces, each listed once and sorted.
func TestBindKeyWidensAKnownKey(t *testing.T) {
	c := config.Config{Keys: []config.Key{{Name: fixture.Key, Destinations: []string{fixture.SSHHost}}}}

	added, err := c.BindKey(config.Binding{Name: fixture.Key, Destinations: []string{fixture.SSHHost, fixture.OtherSSHHost}, Namespaces: []string{fixture.Namespace}})

	// Stop when the binding is turned away
	if err != nil || added {
		t.Fatalf("BindKey() = %v, %v, want false, nil", added, err)
	}
	want := []config.Key{{Name: fixture.Key, Destinations: []string{fixture.OtherSSHHost, fixture.SSHHost}, Namespaces: []string{fixture.Namespace}}}
	// Require the wider binding
	if diff := cmp.Diff(want, c.Keys); diff != "" {
		t.Errorf("keys (-want +got):\n%s", diff)
	}
}

// A binding that names no key, binds the key to nothing, or names a destination or namespace in another form is
// turned away and leaves the keys as they were.
func TestBindKeyTurnsAwayABrokenBinding(t *testing.T) {
	cases := map[string]config.Binding{
		"no name":              {Destinations: []string{fixture.SSHHost}},
		"bound to nothing":     {Name: fixture.Key},
		"a wildcard":           {Name: fixture.Key, Destinations: []string{fixture.OtherWildcard}},
		"a port past range":    {Name: fixture.Key, Destinations: []string{fixture.SSHHost + ":70000"}},
		"an uppercase host":    {Name: fixture.Key, Destinations: []string{"Remote.example"}},
		"a namespace w/ space": {Name: fixture.Key, Namespaces: []string{"git commits"}},
		"an empty namespace":   {Name: fixture.Key, Namespaces: []string{""}},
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

// A destination takes a host, an address, or either with its port.
func TestCheckDestinationTakesAHostWithItsPort(t *testing.T) {
	// Check every form a destination takes
	for _, d := range []string{fixture.SSHHost, fixture.SSHHost + ":2222", fixture.Address, "[" + fixture.Address + "]:2222", "::1"} {
		err := config.CheckDestination(d)

		// Report a form turned away
		if err != nil {
			t.Errorf("CheckDestination(%q) = %v, want nil", d, err)
		}
	}
}

// Unbinding a key takes it off the home, and an unknown key is turned away.
func TestUnbindKeyTakesTheKeyOff(t *testing.T) {
	c := config.Config{Keys: []config.Key{{Name: fixture.Key, Namespaces: []string{fixture.Namespace}}, {Name: fixture.Fingerprint, Destinations: []string{fixture.SSHHost}}}}

	err := c.UnbindKey(fixture.Key)
	again := c.UnbindKey(fixture.Key)

	// Require the other key alone to stay, and the second unbind turned away
	if err != nil || !errors.Is(again, config.ErrUnknownKey) || len(c.Keys) != 1 || c.Keys[0].Name != fixture.Fingerprint {
		t.Errorf("UnbindKey() = %v, then %v, keys %v, want nil, ErrUnknownKey and the other key", err, again, c.Keys)
	}
}

// A settings file that lists a key twice, or a key bound to nothing, is malformed.
func TestParseTurnsAwayABrokenKey(t *testing.T) {
	cases := map[string]string{
		"listed twice":     `{"hosts":[],"stores":[],"keys":[{"name":"` + fixture.Key + `","namespaces":["git"]},{"name":"` + fixture.Key + `","namespaces":["git"]}]}`,
		"bound to nothing": `{"hosts":[],"stores":[],"keys":[{"name":"` + fixture.Key + `"}]}`,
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

package config_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// A feature's sign-in lands in the settings with the feature as the one who needs it.
func TestNeedOAuthListsTheFeature(t *testing.T) {
	var c config.Config

	err := c.NeedOAuth(fixture.Feature, config.OAuth{Name: fixture.SignIn, Token: fixture.TokenEndpoint})

	// Stop when the sign-in is turned away
	if err != nil {
		t.Fatalf("NeedOAuth() = %v", err)
	}
	want := []config.OAuth{{Name: fixture.SignIn, Token: fixture.TokenEndpoint, NeededBy: []string{fixture.Feature}}}
	// Report the sign-ins the settings hold
	if diff := cmp.Diff(want, c.OAuth); diff != "" {
		t.Errorf("OAuth (-want +got):\n%s", diff)
	}
}

// Two features that need one sign-in share its entry, both named among who needs it.
func TestNeedOAuthSharesOneEntry(t *testing.T) {
	var c config.Config
	_ = c.NeedOAuth(fixture.Feature, config.OAuth{Name: fixture.SignIn, Token: fixture.TokenEndpoint})

	err := c.NeedOAuth(fixture.OtherFeature, config.OAuth{Name: fixture.SignIn, Token: fixture.TokenEndpoint})

	// Stop when the second feature is turned away
	if err != nil {
		t.Fatalf("NeedOAuth() = %v", err)
	}
	want := []config.OAuth{{Name: fixture.SignIn, Token: fixture.TokenEndpoint, NeededBy: []string{fixture.Feature, fixture.OtherFeature}}}
	// Report the sign-ins the settings hold
	if diff := cmp.Diff(want, c.OAuth); diff != "" {
		t.Errorf("OAuth (-want +got):\n%s", diff)
	}
}

// A sign-in that breaks a rule of its fields, or names another token endpoint under a name in use, is turned away.
func TestNeedOAuthTurnsAwayASignInOutsideTheRules(t *testing.T) {
	entries := map[string]config.OAuth{
		"lowercase name":         {Name: "example_signin", Token: fixture.TokenEndpoint},
		"empty name":             {Token: fixture.TokenEndpoint},
		"plain HTTP":             {Name: fixture.SignIn, Token: "http://" + fixture.Host + fixture.EndpointPath},
		"token with a query":     {Name: fixture.SignIn, Token: fixture.TokenEndpoint + "?grant=code"},
		"token with a fragment":  {Name: fixture.SignIn, Token: fixture.TokenEndpoint + "#top"},
		"token with a user":      {Name: fixture.SignIn, Token: "https://user@" + fixture.Host + fixture.EndpointPath},
		"token without a host":   {Name: fixture.SignIn, Token: "https://" + fixture.EndpointPath},
		"token on its own port":  {Name: fixture.SignIn, Token: "https://" + fixture.Host + ":8443" + fixture.EndpointPath},
		"revoke over plain HTTP": {Name: fixture.SignIn, Token: fixture.TokenEndpoint, Revoke: "http://" + fixture.Host + "/oauth/revoke"},
		"other token, one name":  {Name: fixture.SignIn, Token: "https://" + fixture.OtherHost + fixture.EndpointPath},
	}
	// Hand every sign-in to settings that hold the fixture's sign-in
	for name, o := range entries {
		t.Run(name, func(t *testing.T) {
			var c config.Config
			_ = c.NeedOAuth(fixture.OtherFeature, config.OAuth{Name: fixture.SignIn, Token: fixture.TokenEndpoint})

			err := c.NeedOAuth(fixture.Feature, o)

			// Require the sign-in turned away as invalid
			if !errors.Is(err, config.ErrInvalid) {
				t.Errorf("NeedOAuth(%+v) = %v, want ErrInvalid", o, err)
			}
		})
	}
}

// Releasing a feature drops the sign-ins it alone needed and keeps the ones another feature needs.
func TestReleaseDropsASignInLeftUnneeded(t *testing.T) {
	var c config.Config
	_ = c.NeedOAuth(fixture.Feature, config.OAuth{Name: fixture.SignIn, Token: fixture.TokenEndpoint})
	_ = c.NeedOAuth(fixture.Feature, config.OAuth{Name: fixture.Secret, Token: fixture.TokenEndpoint})
	_ = c.NeedOAuth(fixture.OtherFeature, config.OAuth{Name: fixture.Secret, Token: fixture.TokenEndpoint})

	c.Release(fixture.Feature)

	want := []config.OAuth{{Name: fixture.Secret, Token: fixture.TokenEndpoint, NeededBy: []string{fixture.OtherFeature}}}
	// Report the sign-ins the settings keep
	if diff := cmp.Diff(want, c.OAuth); diff != "" {
		t.Errorf("OAuth (-want +got):\n%s", diff)
	}
}

// Settings that list one sign-in's name twice fail to load, as the proxy keeps one sign-in's tokens per name.
func TestLoadTurnsAwayASignInListedTwice(t *testing.T) {
	home := t.TempDir()
	entry := fmt.Sprintf(`{"name": %q, "token": %q, "neededBy": [%q]}`, fixture.SignIn, fixture.TokenEndpoint, fixture.Feature)
	_ = os.WriteFile(filepath.Join(home, config.File), []byte(`{"stores": [], "hosts": [], "oauth": [`+entry+`, `+entry+`]}`), 0o600)

	_, err := config.Load(home)

	// Require the settings turned away
	if !errors.Is(err, config.ErrMalformed) {
		t.Errorf("Load() = %v, want ErrMalformed", err)
	}
}

// A sign-in whose tool checks its tokens keeps that mark in the settings, and one with stand-ins leaves the default out.
func TestNeedOAuthKeepsWhetherTheToolTakesStandIns(t *testing.T) {
	var c config.Config
	_ = c.NeedOAuth(fixture.Feature, config.OAuth{Name: fixture.SignIn, Token: fixture.TokenEndpoint, Standins: new(true)})

	err := c.NeedOAuth(fixture.Feature, config.OAuth{Name: fixture.VerifiedSignIn, Token: fixture.TokenEndpoint, Standins: new(false)})

	// Stop when the sign-in is turned away
	if err != nil {
		t.Fatalf("NeedOAuth() = %v", err)
	}
	want := []config.OAuth{
		{Name: fixture.SignIn, Token: fixture.TokenEndpoint, NeededBy: []string{fixture.Feature}},
		{Name: fixture.VerifiedSignIn, Token: fixture.TokenEndpoint, Standins: new(false), NeededBy: []string{fixture.Feature}},
	}
	// Report the sign-ins the settings hold
	if diff := cmp.Diff(want, c.OAuth); diff != "" {
		t.Errorf("OAuth (-want +got):\n%s", diff)
	}
}

// A sign-in runs with stand-ins unless its tool checks its tokens, and then only while the user lets its tokens pass.
func TestASignInIsActiveWithStandInsOrPassingThrough(t *testing.T) {
	entries := map[string]struct {
		o    config.OAuth
		want bool
	}{
		"stand-ins":         {config.OAuth{Name: fixture.SignIn}, true},
		"stand-ins passing": {config.OAuth{Name: fixture.SignIn, Passthrough: true}, true},
		"verified":          {config.OAuth{Name: fixture.SignIn, Standins: new(false)}, false},
		"verified passing":  {config.OAuth{Name: fixture.SignIn, Standins: new(false), Passthrough: true}, true},
	}
	// Ask every sign-in whether it runs
	for name, e := range entries {
		t.Run(name, func(t *testing.T) {
			got := e.o.Active()

			// Require the sign-in to run exactly where it takes stand-ins or passes its tokens
			if got != e.want {
				t.Errorf("Active() = %v, want %v", got, e.want)
			}
		})
	}
}

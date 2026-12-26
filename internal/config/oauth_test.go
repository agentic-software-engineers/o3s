package config_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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
		"key over plain HTTP":    {Name: fixture.SignIn, Token: fixture.TokenEndpoint, Keys: []config.KeyEndpoint{{URL: "http://" + fixture.Host + fixture.KeyPath, Field: fixture.KeyField}}},
		"key in a nested field":  {Name: fixture.SignIn, Token: fixture.TokenEndpoint, Keys: []config.KeyEndpoint{{URL: fixture.KeyEndpoint, Field: "data.raw_key"}}},
		"key without a field":    {Name: fixture.SignIn, Token: fixture.TokenEndpoint, Keys: []config.KeyEndpoint{{URL: fixture.KeyEndpoint}}},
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

// A sign-in whose tool checks its tokens keeps that mark in the settings, and one with stand-ins leaves the default
// out.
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

// Passthrough turns on and off for a sign-in the settings hold, its other fields kept.
func TestSetPassthroughLetsASignInsTokensPassAndKeepsThemAgain(t *testing.T) {
	var c config.Config
	_ = c.NeedOAuth(fixture.Feature, config.OAuth{Name: fixture.SignIn, Token: fixture.TokenEndpoint})

	on := c.SetPassthrough(fixture.SignIn, true)
	passing := c.OAuth[0].Passthrough
	off := c.SetPassthrough(fixture.SignIn, false)

	// Require passthrough on after the first call and off after the second
	if on != nil || off != nil || !passing || c.OAuth[0].Passthrough {
		t.Errorf("SetPassthrough() = %v then %v, passthrough %v then %v, want on then off", on, off, passing, c.OAuth[0].Passthrough)
	}
}

// Passthrough turns away a name the settings hold no sign-in under, a secret's name among them.
func TestSetPassthroughTurnsAwayANameWithoutASignIn(t *testing.T) {
	var c config.Config
	_ = c.NeedOAuth(fixture.Feature, config.OAuth{Name: fixture.SignIn, Token: fixture.TokenEndpoint})

	err := c.SetPassthrough(fixture.Secret, true)

	// Require the name turned away as no sign-in
	if !errors.Is(err, config.ErrUnknownSignIn) {
		t.Errorf("SetPassthrough(%s) = %v, want ErrUnknownSignIn", fixture.Secret, err)
	}
}

// A host's binding of a sign-in places its tokens in a header alone, so settings that bind it in the body, the query
// or a client certificate fail to save, with the sign-in named and the file as it was.
func TestSaveHoldsASignInsBindingToTheHeader(t *testing.T) {
	sites := map[string]struct {
		inject []string
		ok     bool
	}{
		"header":       {[]string{config.HeaderSite}, true},
		"named header": {[]string{config.HeaderSite + ":Authorization"}, true},
		"default":      {nil, true},
		"body":         {[]string{config.BodySite}, false},
		"query":        {[]string{config.QuerySite}, false},
		"cert":         {[]string{config.Cert}, false},
		"header, body": {[]string{config.HeaderSite, config.BodySite}, false},
	}
	// Bind the sign-in in every way
	for name, s := range sites {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			var c config.Config
			_ = c.NeedOAuth(fixture.Feature, config.OAuth{Name: fixture.SignIn, Token: fixture.TokenEndpoint})
			_, _ = c.Allow(config.Change{Name: fixture.Host, Secrets: []config.Binding{{Name: fixture.SignIn, Inject: s.inject}}})

			err := c.Save(home)

			_, statErr := os.Stat(filepath.Join(home, config.File))
			// Require a header saved, and any other site turned away as invalid with the sign-in named and nothing written
			if s.ok && err != nil || !s.ok && (!errors.Is(err, config.ErrInvalid) || !strings.Contains(err.Error(), fixture.SignIn) || statErr == nil) {
				t.Errorf("Save(%v) = %v, want ok %v", s.inject, err, s.ok)
			}
		})
	}
}

// A feature's host that binds a sign-in outside the header fails to save, whichever of the two lands first.
func TestSaveHoldsAFeaturesSignInToTheHeader(t *testing.T) {
	signIn := config.OAuth{Name: fixture.SignIn, Token: fixture.TokenEndpoint}
	host := config.Change{Name: fixture.Host, Ports: []int{fixture.Port}, Secrets: []config.Binding{{Name: fixture.SignIn, Inject: []string{config.BodySite}}}}
	var signInFirst, hostFirst config.Config
	_ = signInFirst.NeedOAuth(fixture.Feature, signIn)
	_ = signInFirst.Need(fixture.Feature, host)
	_ = hostFirst.Need(fixture.Feature, host)
	_ = hostFirst.NeedOAuth(fixture.Feature, signIn)

	afterSignIn := signInFirst.Save(t.TempDir())
	afterHost := hostFirst.Save(t.TempDir())

	// Require both orders turned away as invalid
	if !errors.Is(afterSignIn, config.ErrInvalid) || !errors.Is(afterHost, config.ErrInvalid) {
		t.Errorf("Save() = %v and %v, want ErrInvalid from both", afterSignIn, afterHost)
	}
}

// Taking a host off leaves no settings behind that the next load refuses, as the save holds the settings that remain
// to every rule.
func TestSaveTurnsAwaySettingsTheLoadRefuses(t *testing.T) {
	home := t.TempDir()
	var c config.Config
	_ = c.NeedOAuth(fixture.Feature, config.OAuth{Name: fixture.SignIn, Token: fixture.TokenEndpoint, Keys: []config.KeyEndpoint{{URL: fixture.KeyEndpoint, Field: fixture.KeyField}}})
	_, _ = c.Allow(config.Change{Name: fixture.Host, Ports: []int{fixture.Port}, Secrets: []config.Binding{{Name: fixture.SignIn}}})
	_ = c.Save(home)
	before, _ := os.ReadFile(filepath.Join(home, config.File))
	_, _ = c.Remove(fixture.Host)

	err := c.Save(home)

	after, _ := os.ReadFile(filepath.Join(home, config.File))
	_, loadErr := config.Load(home)
	// Require the save turned away, naming the key endpoint, and the file as it was and still loading
	if err == nil || !strings.Contains(err.Error(), fixture.KeyEndpoint) || string(after) != string(before) || loadErr != nil {
		t.Errorf("Save() = %v, then Load() = %v", err, loadErr)
	}
}

// A feature may change the sign-in it needs alone, and one that needs a sign-in another feature needs too is turned
// away where its endpoints or its stand-ins differ.
func TestNeedOAuthTurnsAwayASignInThatDiffersFromAnothers(t *testing.T) {
	keys := []config.KeyEndpoint{{URL: fixture.KeyEndpoint, Field: fixture.KeyField}}
	tests := map[string]struct {
		by   string
		o    config.OAuth
		want error
	}{
		"the same feature, other keys": {fixture.Feature, config.OAuth{Name: fixture.SignIn, Token: fixture.TokenEndpoint}, nil},
		"another feature, alike":       {fixture.OtherFeature, config.OAuth{Name: fixture.SignIn, Token: fixture.TokenEndpoint, Revoke: fixture.RevokeEndpoint, Keys: keys}, nil},
		"another feature, no keys":     {fixture.OtherFeature, config.OAuth{Name: fixture.SignIn, Token: fixture.TokenEndpoint, Revoke: fixture.RevokeEndpoint}, config.ErrInvalid},
		"another feature, no revoke":   {fixture.OtherFeature, config.OAuth{Name: fixture.SignIn, Token: fixture.TokenEndpoint, Keys: keys}, config.ErrInvalid},
		"another feature, checking":    {fixture.OtherFeature, config.OAuth{Name: fixture.SignIn, Token: fixture.TokenEndpoint, Revoke: fixture.RevokeEndpoint, Keys: keys, Standins: new(false)}, config.ErrInvalid},
	}
	// Need the sign-in in every way after the feature that needs it first
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			var c config.Config
			_ = c.NeedOAuth(fixture.Feature, config.OAuth{Name: fixture.SignIn, Token: fixture.TokenEndpoint, Revoke: fixture.RevokeEndpoint, Keys: keys})

			err := c.NeedOAuth(tt.by, tt.o)

			// Require the sign-in taken or turned away as invalid
			if !errors.Is(err, tt.want) {
				t.Errorf("NeedOAuth() = %v, want %v", err, tt.want)
			}
		})
	}
}

// Settings whose host binds a sign-in in the body or the query fail to load, naming the sign-in, the host and the site.
func TestLoadTurnsAwayASignInBoundOutsideTheHeader(t *testing.T) {
	// Load settings that bind the sign-in at every site outside a header
	for _, site := range []string{config.BodySite, config.QuerySite} {
		t.Run(site, func(t *testing.T) {
			home := t.TempDir()
			signIn := fmt.Sprintf(`{"name": %q, "token": %q, "neededBy": [%q]}`, fixture.SignIn, fixture.TokenEndpoint, fixture.Feature)
			host := fmt.Sprintf(`{"name": %q, "ports": [%d], "secrets": [{"name": %q, "inject": [%q]}], "neededBy": {"run": ["user"]}}`, fixture.Host, fixture.Port, fixture.SignIn, site)
			_ = os.WriteFile(filepath.Join(home, config.File), []byte(`{"stores": [], "hosts": [`+host+`], "oauth": [`+signIn+`]}`), 0o600)

			_, err := config.Load(home)

			// Require the settings turned away with the sign-in, the host and the site named
			if msg := fmt.Sprint(err); !errors.Is(err, config.ErrMalformed) || !strings.Contains(msg, fixture.SignIn) || !strings.Contains(msg, fixture.Host) || !strings.Contains(msg, site) {
				t.Errorf("Load() = %v, want ErrMalformed naming %s, %s and %s", err, fixture.SignIn, fixture.Host, site)
			}
		})
	}
}

// A sign-in keeps the endpoints that mint a key from it, as its feature names them now.
func TestNeedOAuthKeepsTheEndpointsThatMintKeys(t *testing.T) {
	var c config.Config
	_ = c.NeedOAuth(fixture.Feature, config.OAuth{Name: fixture.SignIn, Token: fixture.TokenEndpoint})
	keys := []config.KeyEndpoint{{URL: fixture.KeyEndpoint, Field: fixture.KeyField}}

	err := c.NeedOAuth(fixture.Feature, config.OAuth{Name: fixture.SignIn, Token: fixture.TokenEndpoint, Keys: keys})

	want := []config.OAuth{{Name: fixture.SignIn, Token: fixture.TokenEndpoint, Keys: keys, NeededBy: []string{fixture.Feature}}}
	// Require the key endpoint on the sign-in
	if diff := cmp.Diff(want, c.OAuth); err != nil || diff != "" {
		t.Errorf("NeedOAuth() = %v, OAuth (-want +got):\n%s", err, diff)
	}
}

// Settings whose sign-in mints a key on a host that binds no such sign-in while the cage runs fail to load, naming the
// sign-in, the endpoint and the host, as the stand-in the mint carries reaches only a host that binds it.
func TestLoadTurnsAwayAKeyEndpointOnAHostWithoutTheSignIn(t *testing.T) {
	hosts := map[string]string{
		"binding another secret": fmt.Sprintf(`{"name": %q, "ports": [%d], "secrets": [{"name": %q}], "neededBy": {"run": ["user"]}}`, fixture.Host, fixture.Port, fixture.Secret),
		"binding it elsewhere":   fmt.Sprintf(`{"name": %q, "ports": [%d], "secrets": [{"name": %q}], "neededBy": {"run": ["user"]}}`, fixture.OtherHost, fixture.Port, fixture.SignIn),
		"binding it in a build":  fmt.Sprintf(`{"name": %q, "ports": [%d], "secrets": [{"name": %q}], "neededBy": {"build": ["user"]}}`, fixture.Host, fixture.Port, fixture.SignIn),
		"binding it off 443":     fmt.Sprintf(`{"name": %q, "ports": [%d], "secrets": [{"name": %q}], "neededBy": {"run": ["user"]}}`, fixture.Host, fixture.OtherPort, fixture.SignIn),
	}
	// Load the sign-in beside every host that leaves its key endpoint unbound
	for name, host := range hosts {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			signIn := fmt.Sprintf(`{"name": %q, "token": %q, "keys": [{"url": %q, "field": %q}], "neededBy": [%q]}`, fixture.SignIn, fixture.TokenEndpoint, fixture.KeyEndpoint, fixture.KeyField, fixture.Feature)
			_ = os.WriteFile(filepath.Join(home, config.File), []byte(`{"stores": [], "hosts": [`+host+`], "oauth": [`+signIn+`]}`), 0o600)

			_, err := config.Load(home)

			// Require the settings turned away with the sign-in, the endpoint and the host named
			if msg := fmt.Sprint(err); !errors.Is(err, config.ErrMalformed) || !strings.Contains(msg, fixture.SignIn) || !strings.Contains(msg, fixture.KeyEndpoint) || !strings.Contains(msg, fixture.Host+",") {
				t.Errorf("Load() = %v, want ErrMalformed naming %s, %s and %s", err, fixture.SignIn, fixture.KeyEndpoint, fixture.Host)
			}
		})
	}
}

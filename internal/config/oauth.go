package config

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// OAuth is a sign-in whose tokens the proxy keeps on the host: the token endpoint's answers hand the cage stand-ins,
// and the hosts that bind the sign-in by its name take the tokens back in place of them.
type OAuth struct {
	// Name names the sign-in, the name a host's binding carries it under.
	Name string `json:"name"`
	// Token is the token endpoint's address, whose answers the proxy keeps the tokens of.
	Token string `json:"token"`
	// Revoke is the revocation endpoint's address, where the host answers a revoke itself and drops the grant, empty
	// for a sign-in that names none.
	Revoke string `json:"revoke,omitempty"`
	// Standins is false for a tool that checks its tokens, which a stand-in fails, so it runs only while its tokens pass
	// through. Empty takes stand-ins.
	Standins *bool `json:"standins,omitempty"`
	// Keys are the endpoints whose answers mint a long-lived key from the sign-in, each with the field the key comes
	// back in.
	Keys []KeyEndpoint `json:"keys,omitempty"`
	// Passthrough lets the sign-in's real tokens reach the cage, which the user sets.
	Passthrough bool `json:"passthrough,omitempty"`
	// NeededBy lists who needs the sign-in: the user or a feature by its id.
	NeededBy []string `json:"neededBy"`
}

// KeyEndpoint is an endpoint whose 2xx answer mints a long-lived key from a sign-in: its address, in the token
// endpoint's form, and the one top-level field of the answer that holds the key.
type KeyEndpoint struct {
	URL   string `json:"url"`
	Field string `json:"field"`
}

// keyField matches the name of one top-level field of a JSON or form answer.
var keyField = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// tokenEndpoint matches a token endpoint's address: HTTPS to a host on its default port, with a path and neither a
// query nor a fragment.
var tokenEndpoint = regexp.MustCompile(`^https://[A-Za-z0-9.-]+/[^?#\s]*$`)

// TokenPort is the port a token endpoint answers on.
const TokenPort = 443

// StandIns reports whether the sign-in's tool takes stand-ins for its tokens.
func (o OAuth) StandIns() bool {
	return o.Standins == nil || *o.Standins
}

// Active reports whether the sign-in runs: with stand-ins, or with its real tokens where the user lets them pass.
func (o OAuth) Active() bool {
	return o.StandIns() || o.Passthrough
}

// Host is the token endpoint's host.
func (o OAuth) Host() string {
	return hostOf(o.Token)
}

// validateOAuth holds a sign-in's fields to the forms the settings take, naming the first rule it breaks.
func validateOAuth(o OAuth) error {
	// Require the name to read as a binding's name
	if !envName.MatchString(o.Name) {
		return fmt.Errorf("%w sign-in %q, want an uppercase env name", ErrInvalid, o.Name)
	}
	// Require the token endpoint as an HTTPS address without a query or a fragment
	if !tokenEndpoint.MatchString(o.Token) {
		return fmt.Errorf("%w token endpoint %q of %s, want an address like https://example.com/oauth/token", ErrInvalid, o.Token, o.Name)
	}
	// Require a revocation endpoint, where the sign-in names one, in the token endpoint's form
	if o.Revoke != "" && !tokenEndpoint.MatchString(o.Revoke) {
		return fmt.Errorf("%w revocation endpoint %q of %s, want an address like https://example.com/oauth/revoke", ErrInvalid, o.Revoke, o.Name)
	}
	// Require each key endpoint in the token endpoint's form, with one top-level field
	for _, k := range o.Keys {
		// Name a key endpoint whose address breaks the form
		if !tokenEndpoint.MatchString(k.URL) {
			return fmt.Errorf("%w key endpoint %q of %s, want an address like https://example.com/api/keys", ErrInvalid, k.URL, o.Name)
		}
		// Name a key field that is no single top-level name
		if !keyField.MatchString(k.Field) {
			return fmt.Errorf("%w key field %q of %s at %s, want one top-level field like raw_key", ErrInvalid, k.Field, o.Name, k.URL)
		}
	}
	return nil
}

// NeedOAuth lists a feature among who needs a sign-in, adding the sign-in where the settings lack it. A sign-in the
// settings hold under the name keeps its token endpoint, and one that names another is turned away.
func (c *Config) NeedOAuth(by string, o OAuth) error {
	// Turn away a sign-in that breaks a rule of a field
	if err := validateOAuth(o); err != nil {
		return err
	}
	// Turn away a sign-in a host binds outside a header
	for _, h := range c.Hosts {
		// Name the host's first binding of the sign-in outside a header
		if err := (Config{OAuth: []OAuth{o}}).signInSites(h); err != nil {
			return err
		}
	}
	i := slices.IndexFunc(c.OAuth, func(held OAuth) bool { return held.Name == o.Name })
	standins := o.Standins
	// Leave the default out, so a sign-in with stand-ins reads alike however its feature spells it
	if o.StandIns() {
		standins = nil
	}
	// Add a sign-in the settings lack
	if i < 0 {
		c.OAuth = append(c.OAuth, OAuth{Name: o.Name, Token: o.Token, Revoke: o.Revoke, Keys: o.Keys, Standins: standins, NeededBy: []string{by}})
		c.order()
		return nil
	}
	// Turn away a second token endpoint under one name
	if c.OAuth[i].Token != o.Token {
		return fmt.Errorf("%w sign-in %s at %s, the settings hold it at %s", ErrInvalid, o.Name, o.Token, c.OAuth[i].Token)
	}
	c.OAuth[i].Standins, c.OAuth[i].Revoke, c.OAuth[i].Keys = standins, o.Revoke, o.Keys
	// Keep a reason the sign-in lists already
	if !slices.Contains(c.OAuth[i].NeededBy, by) {
		c.OAuth[i].NeededBy = append(slices.Clone(c.OAuth[i].NeededBy), by)
	}
	return nil
}

// releaseOAuth takes a feature off every sign-in and drops the sign-ins left unneeded.
func (c *Config) releaseOAuth(by string) {
	kept := c.OAuth[:0:0]
	// Take the feature off every sign-in
	for _, o := range c.OAuth {
		o.NeededBy = slices.DeleteFunc(slices.Clone(o.NeededBy), func(r string) bool { return r == by })
		// Keep a sign-in someone still needs
		if len(o.NeededBy) > 0 {
			kept = append(kept, o)
		}
	}
	c.OAuth = kept
}

// checkOAuth holds every sign-in to the rules o3s writes them by, and names the first that breaks one.
func (c Config) checkOAuth() error {
	names := map[string]bool{}
	// Check every sign-in
	for _, o := range c.OAuth {
		// Name a sign-in that breaks a rule of a field
		if err := validateOAuth(o); err != nil {
			return err
		}
		// Name a sign-in that lacks a reason, lists one twice, or is listed twice itself
		if !(NeededBy{Run: o.NeededBy}).listed() || len(o.NeededBy) == 0 || names[o.Name] {
			return fmt.Errorf("sign-in %s lacks a reason, lists one twice, or is listed twice", o.Name)
		}
		names[o.Name] = true
		// Name a key endpoint on a host that binds no such sign-in while the cage runs
		for _, k := range o.Keys {
			// Name the first key endpoint whose host leaves the sign-in unbound
			if host := hostOf(k.URL); !c.bindsWhileRunning(host, o.Name) {
				return fmt.Errorf("key endpoint %s of sign-in %s is on %s, which binds no %s while the cage runs", k.URL, o.Name, host, o.Name)
			}
		}
	}
	return nil
}

// bindsWhileRunning reports whether a host the cage reaches while it runs binds the secret or sign-in by its name.
func (c Config) bindsWhileRunning(host, name string) bool {
	return slices.ContainsFunc(c.Hosts, func(h Host) bool {
		return h.Needed(Run) && spelling(h.Name) == spelling(host) && slices.Contains(h.SecretNames(), name)
	})
}

// hostOf is the host of an address, empty for one that fails to read.
func hostOf(address string) string {
	u, err := url.Parse(address)
	// Name no host for an address that fails to read
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// SignIn hands back the sign-in whose token endpoint a request to the host, the port and the path reaches, and reports
// whether one does. The host reads in any case and the path exactly.
func (c Config) SignIn(host string, port int, path string) (OAuth, bool) {
	i := slices.IndexFunc(c.OAuth, func(o OAuth) bool {
		u, err := url.Parse(o.Token)
		// Pass over an address that fails to read
		if err != nil {
			return false
		}
		return strings.EqualFold(u.Hostname(), host) && port == TokenPort && u.Path == path
	})
	// Report an address no sign-in names
	if i < 0 {
		return OAuth{}, false
	}
	return c.OAuth[i], true
}

// FindSignIn hands back the sign-in the settings hold under a name, and reports whether they hold one.
func (c Config) FindSignIn(name string) (OAuth, bool) {
	i := slices.IndexFunc(c.OAuth, func(o OAuth) bool { return o.Name == name })
	// Report a name the settings hold no sign-in under
	if i < 0 {
		return OAuth{}, false
	}
	return c.OAuth[i], true
}

// SetPassthrough lets a sign-in's real tokens reach the cage, or keeps them on the host again, and turns away a name
// the settings hold no sign-in under.
func (c *Config) SetPassthrough(name string, on bool) error {
	i := slices.IndexFunc(c.OAuth, func(o OAuth) bool { return o.Name == name })
	// Turn away a name the settings hold no sign-in under
	if i < 0 {
		return fmt.Errorf("%w %s", ErrUnknownSignIn, name)
	}
	c.OAuth[i].Passthrough = on
	return nil
}

// signInSites turns away a host that binds a sign-in outside a header, the one site the proxy swaps a sign-in's tokens
// in, naming the sign-in.
func (c Config) signInSites(h Host) error {
	// Look at every binding of the host
	for _, b := range h.Secrets {
		// Pass over a binding of a secret
		if _, ok := c.FindSignIn(b.Name); !ok {
			continue
		}
		// Name the first site outside a header
		for _, site := range b.Inject {
			// Name a site other than a header
			if _, named := HeaderOf(site); site != HeaderSite && !named {
				return fmt.Errorf("%w inject %q of sign-in %s on %s, want header or header:<name>", ErrInvalid, site, b.Name, h.Name)
			}
		}
	}
	return nil
}

package config

import (
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// RightsSpec is what a feature declares about a token it needs, a secret or a sign-in by its name: the rights its tools
// need, the request whose answer names the token's rights in a header, and the page that lists them where no read
// names them.
type RightsSpec struct {
	Name string   `json:"name"`
	Need []string `json:"need"`
	// Read is the address the host requests with the real token, whose answer names the rights in Header.
	Read   string `json:"read"`
	Header string `json:"header"`
	// Link is the page that lists the token's rights, which the overview names where the read names none.
	Link string `json:"link"`
}

// Rights is how the host reads a token's rights, and what each feature that declares them needs, by the feature's id.
type Rights struct {
	Name   string `json:"name"`
	Read   string `json:"read,omitempty"`
	Header string `json:"header,omitempty"`
	Link   string `json:"link,omitempty"`
	// Need lists the rights each feature's tools need, by the feature's id.
	Need map[string][]string `json:"need"`
}

// Needed lists the rights every feature needs, each once, in order.
func (r Rights) Needed() []string {
	var out []string
	// Take the rights of every feature
	for _, need := range r.Need {
		out = append(out, need...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// validateRights holds a declaration's fields to the forms the settings take, naming the first rule it breaks.
func validateRights(r RightsSpec) error {
	// Require the name to read as a secret's or a sign-in's
	if !envName.MatchString(r.Name) {
		return fmt.Errorf("%w rights of %q, want an uppercase env name", ErrInvalid, r.Name)
	}
	// Require the read and its header together, the read as an HTTPS address without a query or a fragment
	if (r.Read == "") != (r.Header == "") || (r.Read != "" && !tokenEndpoint.MatchString(r.Read)) {
		return fmt.Errorf("%w rights read %q of %s, want an address like https://example.com/user with the header it names them in", ErrInvalid, r.Read, r.Name)
	}
	// Require the header as one header's name
	if r.Header != "" && !headerName.MatchString(r.Header) {
		return fmt.Errorf("%w rights header %q of %s, want a header name", ErrInvalid, r.Header, r.Name)
	}
	// Require the page that lists the rights as an HTTPS address
	if u, err := url.Parse(r.Link); r.Link != "" && (err != nil || u.Scheme != "https" || u.Host == "") {
		return fmt.Errorf("%w rights link %q of %s, want an address like https://example.com/settings/tokens", ErrInvalid, r.Link, r.Name)
	}
	// Require every right to name something
	if slices.Contains(r.Need, "") {
		return fmt.Errorf("%w empty right among the ones %s needs", ErrInvalid, r.Name)
	}
	return nil
}

// NeedRights takes a feature's declaration of a token's rights into the settings, with what the feature needs under its
// id. A declaration the settings hold keeps how the host reads the rights, and one that reads them elsewhere is turned
// away.
func (c *Config) NeedRights(by string, r RightsSpec) error {
	// Turn away a declaration that breaks a rule of a field
	if err := validateRights(r); err != nil {
		return err
	}
	need := slices.Sorted(slices.Values(r.Need))
	i := slices.IndexFunc(c.Rights, func(held Rights) bool { return held.Name == r.Name })
	// Add a declaration the settings lack
	if i < 0 {
		c.Rights = append(c.Rights, Rights{Name: r.Name, Read: r.Read, Header: r.Header, Link: r.Link, Need: map[string][]string{by: need}})
		c.order()
		return nil
	}
	held := c.Rights[i]
	shared := slices.ContainsFunc(slices.Collect(maps.Keys(held.Need)), func(f string) bool { return f != by })
	// Turn away a read another feature declares otherwise
	if shared && (held.Read != r.Read || held.Header != r.Header || held.Link != r.Link) {
		return fmt.Errorf("%w rights of %s for %s, which read them otherwise than the settings hold for %s", ErrInvalid, r.Name, by, strings.Join(slices.Sorted(maps.Keys(held.Need)), ", "))
	}
	held.Read, held.Header, held.Link = r.Read, r.Header, r.Link
	held.Need = maps.Clone(held.Need)
	held.Need[by] = need
	c.Rights[i] = held
	return nil
}

// releaseRights takes a feature's needs off every declaration and drops the declarations no feature needs any longer.
func (c *Config) releaseRights(by string) {
	kept := c.Rights[:0:0]
	// Take the feature off every declaration
	for _, r := range c.Rights {
		r.Need = maps.Clone(r.Need)
		delete(r.Need, by)
		// Keep a declaration some feature still needs
		if len(r.Need) > 0 {
			kept = append(kept, r)
		}
	}
	c.Rights = kept
}

// checkRights holds every declaration to the rules o3s writes them by, and names the first that breaks one.
func (c Config) checkRights() error {
	names := map[string]bool{}
	// Check every declaration
	for _, r := range c.Rights {
		// Name a declaration that breaks a rule of a field
		if err := validateRights(RightsSpec{Name: r.Name, Read: r.Read, Header: r.Header, Link: r.Link, Need: r.Needed()}); err != nil {
			return err
		}
		// Name a declaration no feature needs, or one listed twice
		if len(r.Need) == 0 || names[r.Name] {
			return fmt.Errorf("rights of %s lack a feature or are listed twice", r.Name)
		}
		names[r.Name] = true
	}
	return nil
}

// RightsOf hands back the declaration of a token's rights, a secret's or a sign-in's by its name, and whether a
// feature declares one.
func (c Config) RightsOf(name string) (Rights, bool) {
	i := slices.IndexFunc(c.Rights, func(r Rights) bool { return r.Name == name })
	// Name no declaration where no feature declares one
	if i < 0 {
		return Rights{}, false
	}
	return c.Rights[i], true
}

// RightsRead hands back the declaration of a secret's rights whose read the host may ask with the secret's real value:
// one that names a read whose host carries the secret on the read's port, so the value goes nowhere the proxy would
// not take it.
func (c Config) RightsRead(name string) (Rights, bool) {
	i := slices.IndexFunc(c.Rights, func(r Rights) bool { return r.Name == name && r.Read != "" })
	// Name no read where no feature declares one for the secret
	if i < 0 {
		return Rights{}, false
	}
	u, err := url.Parse(c.Rights[i].Read)
	// Name no read whose host stays unknown
	if err != nil {
		return Rights{}, false
	}
	port := HTTPSPort
	// Take the port the read names, HTTPS's own where it names none
	if p, err := strconv.Atoi(u.Port()); err == nil {
		port = p
	}
	carried := slices.ContainsFunc(c.Hosts, func(h Host) bool {
		return h.Name == u.Hostname() && slices.Contains(h.Ports, port) && h.Carries(name)
	})
	return c.Rights[i], carried
}

package proxy

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/standin"
)

// carriage is what the bindings of a host make of one request: the secrets it carries with the sites they went to and
// the value its answer's tokens count under, or the rule that turns it away.
type carriage struct {
	// secret names the secrets the request carries, or the one whose rule turns it away.
	secret string
	// sites are where the secrets went, cert where one goes as the client certificate.
	sites []string
	// bought is what the first secret a site of the request carried buys with its answer.
	bought purchase
	// buys reports whether the answer may hand back tokens the secret bought.
	buys bool
	// refused names the rule that turns the request away, empty where none does.
	refused string
}

// inject swaps into a request every secret whose binding allows it, and names the rule of a binding that forbids a
// marker the request still carries. A secret shown as the client certificate goes with every request, so its rules
// hold every request.
func (p *Proxy) inject(r *http.Request, entry string, port int, secs []Secret) (carriage, error) {
	now := time.Now()
	var c carriage
	var forbidden []Secret
	var names []string
	decided := false
	// Swap in each secret its binding allows, in the order the host binds them
	for _, sec := range secs {
		// Leave a sign-in to its own swap, as its stand-ins go in its headers alone
		if sec.SignIn {
			continue
		}
		rule := sec.refusal(r, port, now)
		cert := slices.Contains(sec.Sites, Cert)
		// Turn away every request a client certificate's rules forbid
		if rule != "" && cert {
			return carriage{secret: sec.Name, refused: ruleName(sec.Name, rule)}, nil
		}
		// Hold back a secret whose binding forbids the request, to check its markers once the others are in
		if rule != "" {
			forbidden = append(forbidden, sec)
			continue
		}
		sites, err := p.swapIn(r, entry, sec)
		// Hand back a request too large to carry the secret
		if err != nil {
			return carriage{}, err
		}
		// Let the first secret a site of the request carried decide what its answer buys
		if len(sites) > 0 && !decided {
			decided = true
			c.bought, c.buys = purchaseOf(sec, r)
		}
		// Name the client certificate on every request it goes with
		if cert {
			sites = append(sites, Cert)
		}
		// Note a secret the request carries
		if len(sites) > 0 {
			names = append(names, sec.Name)
			c.sites = append(c.sites, sites...)
		}
	}
	c.secret = strings.Join(names, ",")
	// Turn away a marker that stays where a binding forbids it, after every binding that allows the request took its own
	for _, sec := range forbidden {
		found, err := holds(r, sec.Sites, p.markersOf(entry, sec))
		// Turn away the request where a forbidden site holds a marker, or its body fails to read
		if found || err != nil {
			return carriage{secret: sec.Name, refused: ruleName(sec.Name, sec.refusal(r, port, now))}, err
		}
	}
	return c, nil
}

// swapIn puts a secret where its own marker stands in its sites, and each token the entry holds for it where its
// stand-in stands, and hands back the sites they went to, each once.
func (p *Proxy) swapIn(r *http.Request, entry string, sec Secret) ([]string, error) {
	sites, err := swap(r, sec.Sites, []string{p.markerOf(sec), sec.Value})
	// Hand back a request too large to carry the secret
	if err != nil {
		return nil, err
	}
	bought, err := swap(r, standInSites(sec.Sites), p.exchanged.live(entry, sec.Value))
	// Name each site the stand-ins went to once, after the sites of the secret itself
	for _, site := range bought {
		// Add a site the secret left out
		if !slices.Contains(sites, site) {
			sites = append(sites, site)
		}
	}
	return sites, err
}

// markerOf hands back the marker the cage sends in place of a secret, derived from the home's key and the secret's name,
// and empty while the proxy holds no key.
func (p *Proxy) markerOf(sec Secret) string {
	// Leave the marker empty until the proxy holds the home's key
	if p.markerKey == "" {
		return ""
	}
	return standin.Marker(p.markerKey, sec.Name)
}

// markersOf lists what stands in for a secret in a request: its own marker, and the stand-in of each token the entry
// holds for it.
func (p *Proxy) markersOf(entry string, sec Secret) []string {
	var markers []string
	// Take the secret's marker where the proxy derives one
	if m := p.markerOf(sec); m != "" {
		markers = append(markers, m)
	}
	return append(markers, markersOf(p.exchanged.live(entry, sec.Value))...)
}

// refusal names the rule of a binding that forbids a request to a port: its end once it has come, its ports, its
// methods, or its paths. It is empty where the binding allows the request.
func (s Secret) refusal(r *http.Request, port int, now time.Time) string {
	// Name the first rule the request breaks
	switch {
	case !s.Until.IsZero() && !now.Before(s.Until):
		return "expires"
	case len(s.Ports) > 0 && !slices.Contains(s.Ports, port):
		return "ports"
	case len(s.Methods) > 0 && !slices.Contains(s.Methods, r.Method):
		return "methods"
	case len(s.Paths) > 0 && !pathAllowed(s.Paths, r.URL):
		return "paths"
	}
	return ""
}

// pathAllowed reports whether a request's path, without its query, matches one of the globs. A path that climbs with a
// dot segment, or hides a slash or a backslash inside a segment, matches none, as the host may read it as another
// path.
func pathAllowed(globs []string, u *url.URL) bool {
	// Match no glob with a path that holds a dot segment
	if slices.ContainsFunc(strings.Split(u.Path, "/"), func(seg string) bool { return seg == "." || seg == ".." }) {
		return false
	}
	// Match no glob with a path whose segment hides a separator
	if strings.Contains(strings.ToLower(u.EscapedPath()), "%2f") || strings.Contains(u.Path, `\`) {
		return false
	}
	return slices.ContainsFunc(globs, func(g string) bool { return config.MatchPath(g, u.EscapedPath()) })
}

// ruleName names a rule of a secret's binding the way the settings file names its field.
func ruleName(secret, rule string) string {
	return "secrets." + secret + "." + rule
}

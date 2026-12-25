package proxy

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/config"
)

// carriage is what the bindings of a host make of one request: the secrets it carries with the sites they went to and
// the value its answer's tokens count under, or the rule that turns it away.
type carriage struct {
	// secret names the secrets the request carries, or the one whose rule turns it away.
	secret string
	// sites are where the secrets went, cert where one goes as the client certificate.
	sites []string
	// value is the first secret a site of a request to its token endpoint carried, which buys the tokens its answer
	// hands back. A client certificate owns none.
	value string
	// spec is the spec the answer of value's token endpoint follows.
	spec string
	// buys reports whether a site of a request to a token endpoint carried its secret, so the answer's tokens stay
	// under value.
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
	// Swap in each secret its binding allows, in the order the host binds them
	for _, sec := range secs {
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
		// Let the first secret a site of a request to its token endpoint carried own the tokens its answer hands back
		if len(sites) > 0 && !c.buys && sec.reachesExchange(r) {
			c.value, c.spec, c.buys = sec.Value, sec.Exchange.Spec, true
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

// swapIn puts a secret where the marker stands in its sites, and each token the entry holds for it where its
// stand-in stands, and hands back the sites they went to, each once.
func (p *Proxy) swapIn(r *http.Request, entry string, sec Secret) ([]string, error) {
	sites, err := swap(r, sec.Sites, []string{p.marker, sec.Value})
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

// markersOf lists what stands in for a secret in a request: the marker, and the stand-in of each token the entry holds
// for it.
func (p *Proxy) markersOf(entry string, sec Secret) []string {
	var markers []string
	// Take the marker where the proxy has one
	if p.marker != "" {
		markers = append(markers, p.marker)
	}
	return append(markers, markersOf(p.exchanged.live(entry, sec.Value))...)
}

// reachesExchange reports whether a request goes to the token endpoint the binding declares, the one place whose
// answers hand back tokens the secret buys.
func (s Secret) reachesExchange(r *http.Request) bool {
	return s.Exchange.Path != "" && config.MatchEndpoint(s.Exchange.Path, r.URL.Path)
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

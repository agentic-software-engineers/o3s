package config

import (
	"fmt"
	"net/textproto"
	"regexp"
	"slices"
	"strings"
)

// The sites of a request a binding may place its secret in.
const (
	// HeaderSite places the secret in every header, and HeaderSite with a colon and a name in that header alone.
	HeaderSite = "header"
	// QuerySite places the secret in the address's query.
	QuerySite = "query"
	// BodySite places the secret in the request's body.
	BodySite = "body"
)

var (
	// injectSites lists where the proxy may place a secret in a request, in the order it reads one, and cert, which
	// shows the secret to the host as the proxy's client certificate.
	injectSites = []string{HeaderSite, QuerySite, BodySite, Cert}
	// headerName matches a header's name, a token of RFC 9110.
	headerName = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_`|~-]+$")
	// methodName matches an HTTP method as the allowlist keeps it, in upper case.
	methodName = regexp.MustCompile(`^[A-Z]+(-[A-Z]+)*$`)
	// pathGlob matches a path glob, which starts at the root and leaves the query and fragment out.
	pathGlob = regexp.MustCompile(`^/[^?#\s]*$`)
	// username matches the name a helper answers beside the marker, which a Basic credential keeps apart by a colon.
	username = regexp.MustCompile(`^[^:\s]+$`)
	// Helpers lists the credential helpers a binding may name.
	Helpers = []string{"docker", "git", "npm", "pip"}
)

// RegistrySpec is the registry token spec, the one spec a token endpoint's answer follows, whose answer holds its token
// at the top as token and access_token, beside the refresh_token an offline token asks for.
const RegistrySpec = "registry"

// ExchangeSpecs lists the specs a token endpoint's answer may follow.
var ExchangeSpecs = []string{RegistrySpec}

// endpointPath matches the path of an endpoint, which starts at the root and leaves globs, the query and the fragment
// out.
var endpointPath = regexp.MustCompile(`^/[^?#*\s]*$`)

// Exchange declares the endpoint of a binding's host that hands back tokens bought with the secret, and the spec its
// answer follows, which names the fields that hold a token.
type Exchange struct {
	// Path is the endpoint's path, without its query.
	Path string `json:"path"`
	// Spec is the spec the endpoint's answer follows.
	Spec string `json:"spec"`
}

// String names the endpoint by its spec and path, empty for none.
func (e Exchange) String() string {
	return strings.TrimSpace(e.Spec + " " + e.Path)
}

// validateExchange holds a binding's token endpoint to the form the allowlist takes, naming the rule it breaks.
func validateExchange(b Binding) error {
	// Take a binding that declares no endpoint as it stands
	if b.Exchange == (Exchange{}) {
		return nil
	}
	// Require a path that starts at the root, without a glob or a query
	if !endpointPath.MatchString(b.Exchange.Path) {
		return fmt.Errorf("%w exchange path %q on %s, want a path like /token without a glob or a query", ErrInvalid, b.Exchange.Path, b.Name)
	}
	// Require a spec the proxy reads
	if !slices.Contains(ExchangeSpecs, b.Exchange.Spec) {
		return fmt.Errorf("%w exchange spec %q on %s, want %s", ErrInvalid, b.Exchange.Spec, b.Name, strings.Join(ExchangeSpecs, " or "))
	}
	// Keep a token endpoint off a client certificate, which buys no tokens
	if slices.Contains(b.Inject, Cert) {
		return fmt.Errorf("%w exchange on %s, whose secret goes as the client certificate", ErrInvalid, b.Name)
	}
	return nil
}

// HTTPS is the protocol a binding places its secret in where it names none, a request over HTTPS.
const HTTPS = "https"

// Protocols lists the protocols whose login the proxy places a secret in.
var Protocols = []string{HTTPS}

// DefaultUsername is the name the helpers answer beside the marker where a binding names none.
const DefaultUsername = "o3s"

// AnyRule stands for a methods or paths rule left open to every request.
const AnyRule = "any"

// HeaderOf reads the header a site names, and reports whether the site places the secret in one header alone.
func HeaderOf(site string) (string, bool) {
	return strings.CutPrefix(site, HeaderSite+":")
}

// validateBinding holds the fields of a host's binding to the forms the allowlist takes, naming the first rule it
// breaks.
func validateBinding(host string, b Binding) error {
	// Name rules that lack the secret they bind
	if b.Name == "" {
		return fmt.Errorf("%w rules without a secret on %s", ErrInvalid, host)
	}
	// Require the secret to read as an environment variable
	if !envName.MatchString(b.Name) {
		return fmt.Errorf("%w secret %q, want an uppercase env name", ErrInvalid, b.Name)
	}
	// Require a protocol the proxy places secrets in
	if b.Protocol != "" && !slices.Contains(Protocols, b.Protocol) {
		return fmt.Errorf("%w protocol %q on %s, want %s", ErrInvalid, b.Protocol, b.Name, strings.Join(Protocols, ", "))
	}
	// Require every inject site to be one the proxy knows
	for _, site := range b.Inject {
		// Name the first site the proxy lacks
		if !validSite(site) {
			return fmt.Errorf("%w inject %q, want header, header:<name>, query, body or cert", ErrInvalid, site)
		}
	}
	// Keep a client certificate apart from the sites of a request, as it fills the secret whole
	if slices.Contains(b.Inject, Cert) && len(b.Inject) > 1 {
		return fmt.Errorf("%w inject cert beside %s on %s, want cert alone", ErrInvalid, strings.Join(slices.DeleteFunc(slices.Clone(b.Inject), func(s string) bool { return s == Cert }), ", "), host)
	}
	// Require every method in upper case
	for _, m := range b.Methods {
		// Name the first method in another form
		if !methodName.MatchString(m) {
			return fmt.Errorf("%w method %q on %s, want an HTTP method like GET", ErrInvalid, m, b.Name)
		}
	}
	// Require every path glob to start at the root, with ** as a whole segment
	for _, p := range b.Paths {
		// Name the first glob in another form
		if !validGlob(p) {
			return fmt.Errorf("%w path %q on %s, want a path like /v4/** without a query, with ** as a whole segment", ErrInvalid, p, b.Name)
		}
	}
	// Require every helper to be one o3s serves
	for _, h := range b.Helper {
		// Name the first helper o3s lacks
		if !slices.Contains(Helpers, h) {
			return fmt.Errorf("%w helper %q on %s, want %s", ErrInvalid, h, b.Name, strings.Join(Helpers, ", "))
		}
	}
	// Require a username a Basic credential carries whole
	if b.Username != "" && !username.MatchString(b.Username) {
		return fmt.Errorf("%w username %q on %s, want a name without spaces or colons", ErrInvalid, b.Username, b.Name)
	}
	// Require an end time in the one shape the host process reads
	if b.Expires != "" && !validEndTime(b.Expires) {
		return fmt.Errorf("%w expires %q on %s, want UTC with whole seconds like %s", ErrInvalid, b.Expires, b.Name, EndTimeLayout)
	}
	// Require the binding to name who needs it in each phase it names, each once
	if err := validateNeeds(b); err != nil {
		return err
	}
	return validateExchange(b)
}

// validSite reports whether the proxy knows a site, a header by its name among them.
func validSite(site string) bool {
	// Read a site that names one header by that name
	if name, ok := HeaderOf(site); ok {
		return headerName.MatchString(name)
	}
	return slices.Contains(injectSites, site)
}

// validGlob reports whether a path glob starts at the root, leaves the query out, and holds ** as a whole segment.
func validGlob(p string) bool {
	// Turn away a glob outside the path's own characters
	if !pathGlob.MatchString(p) {
		return false
	}
	// Turn away a segment that holds ** beside anything else
	for seg := range strings.SplitSeq(p, "/") {
		// Name a segment that holds ** among other characters
		if strings.Contains(seg, "**") && seg != "**" {
			return false
		}
	}
	return true
}

// outlives reports whether an end time lies past a limit, an empty end lying within every limit as it follows its host,
// and an empty limit holding every end.
func outlives(end, limit string) bool {
	return limit != "" && end > limit
}

// spelled writes each binding's methods in upper case and its header names in their canonical form, the one way the
// allowlist keeps them.
func spelled(bs []Binding) []Binding {
	out := slices.Clone(bs)
	// Spell every binding
	for i, b := range out {
		b.Methods = slices.Clone(b.Methods)
		// Write each method in upper case
		for j, m := range b.Methods {
			b.Methods[j] = strings.ToUpper(m)
		}
		b.Inject = slices.Clone(b.Inject)
		// Write each header's name in its canonical form
		for j, site := range b.Inject {
			// Spell a site that names one header
			if name, ok := HeaderOf(site); ok && headerName.MatchString(name) {
				b.Inject[j] = HeaderSite + ":" + textproto.CanonicalMIMEHeaderKey(name)
			}
		}
		out[i] = b
	}
	return out
}

// normalBinding keeps each site, method, path and helper of a binding once, in one stable order.
func normalBinding(b Binding) Binding {
	b.Inject = normalInject(b.Inject)
	b.Methods = sortedOnce(b.Methods)
	b.Paths = sortedOnce(b.Paths)
	b.Ports = normalPorts(b.Ports)
	b.Helper = sortedOnce(b.Helper)
	return b
}

// sortedOnce sorts a list and keeps each entry once, leaving an empty list empty.
func sortedOnce(list []string) []string {
	// Keep an empty list as none
	if len(list) == 0 {
		return nil
	}
	list = slices.Clone(list)
	slices.Sort(list)
	return slices.Compact(list)
}

// normalInject keeps each inject site once, in the order the proxy reads a request, every header it names right after
// the header itself in the order of their names.
func normalInject(sites []string) []string {
	var out []string
	// Keep the sites in the proxy's own order
	for _, site := range injectSites {
		// Keep a site the change names
		if slices.Contains(sites, site) {
			out = append(out, site)
		}
		// Follow the header with each one header the change names
		if site == HeaderSite {
			var named []string
			// Take each site that names one header
			for _, s := range sites {
				// Take a header by its name
				if _, ok := HeaderOf(s); ok {
					named = append(named, s)
				}
			}
			out = append(out, sortedOnce(named)...)
		}
	}
	return out
}

// SecretNames lists the names of the secrets a host carries, in the order it binds them.
func (h Host) SecretNames() []string {
	return secretNames(h.Secrets)
}

// Carries reports whether a host binds a secret.
func (h Host) Carries(name string) bool {
	_, ok := h.bindingOf(name)
	return ok
}

// bindingOf hands back the binding of a secret on a host, and reports whether the host carries it.
func (h Host) bindingOf(name string) (int, bool) {
	i := slices.IndexFunc(h.Secrets, func(b Binding) bool { return b.Name == name })
	return i, i >= 0
}

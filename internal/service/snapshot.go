// Package service serves the cage's connections from a home's own files: it keeps a live view of the allowlist and
// the secrets, and runs the proxy and the DNS behind the relay with it.
package service

import (
	"crypto/sha256"
	"log/slog"
	"net/url"
	"path/filepath"
	"slices"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/grants"
	"github.com/agentic-software-engineers/o3s/internal/proxy"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
)

// Files names the home's files the service reads.
type Files struct {
	// Config is the home's allowlist, o3s.json in the home's folder.
	Config string
	// Secrets is the file that holds the real values of the secrets.
	Secrets string
	// Grants is the file that holds the real tokens of the home's sign-ins, in the home's state on the host, which the
	// service reads before it starts.
	Grants string
	// Scopes is the record of the scopes the forge named for each secret, in the home's state on the host, and the
	// service notes none while it is empty.
	Scopes string
	// Rights is the record of what each secret's token may do as the host read it, in the home's state on the host,
	// and the service lists every secret by its scopes alone while it is empty.
	Rights string
}

// Snapshot is one consistent read of the allowlist and the secrets.
type Snapshot struct {
	hosts  []config.Host
	keys   []config.Key
	oauth  []config.OAuth
	rights []config.Rights
	// ends hold when each secret the user set ends, by its name.
	ends  map[string]config.Secret
	store secrets.Store
	ocsf  bool
}

// Load reads the allowlist and the secrets. An allowlist that fails to read leaves every host refused, and a secrets
// file that fails to read leaves every secret empty, each with a log line saying why.
func Load(f Files, log *slog.Logger) *Snapshot {
	s := &Snapshot{}
	c, err := config.Load(filepath.Dir(f.Config))
	// Refuse every host while the allowlist fails to read
	if err != nil {
		log.Error("allowlist unreadable, refusing every host", "err", err)
		return s
	}
	s.hosts, s.keys, s.oauth, s.rights, s.ends, s.ocsf = c.Hosts, c.Keys, c.OAuth, c.Rights, c.Secrets, c.OCSF
	store, err := secrets.Load(f.Secrets)
	// Send every secret empty while the secrets fail to read
	if err != nil {
		log.Error("secrets unreadable, sending every secret empty", "err", err)
	}
	s.store = store
	return s
}

// open hands back the allowlist of a phase with the hosts whose end time has come left out.
func (s *Snapshot) open(p config.Phase, now time.Time) *config.Config {
	c := &config.Config{}
	// Keep each host the phase needs that is still open
	for _, h := range s.hosts {
		// Keep a host the phase needs whose end time is still ahead, or that stays open for good
		if h.Needed(p) && !h.Expired(now) {
			c.Hosts = append(c.Hosts, h)
		}
	}
	// Open the endpoints of every sign-in that runs, after the hosts the allowlist holds
	for _, o := range s.running(p) {
		// Open each endpoint the sign-in names on its port
		for _, endpoint := range []string{o.Token, o.Revoke} {
			u, err := url.Parse(endpoint)
			// Pass over an endpoint the sign-in leaves out
			if endpoint == "" || err != nil {
				continue
			}
			c.Hosts = append(c.Hosts, config.Host{Name: u.Hostname(), Ports: []int{config.TokenPort}, NeededBy: config.NeededBy{Run: o.NeededBy}})
		}
	}
	return c
}

// running hands back the sign-ins that run in a phase: every active one while the cage runs, and none while its image
// builds.
func (s *Snapshot) running(p config.Phase) []config.OAuth {
	// Run no sign-in while the cage's image builds
	if p != config.Run {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(s.oauth), func(o config.OAuth) bool { return !o.Active() })
}

// SignIns hands back the sign-ins that run in a phase, with their endpoints and their mode.
func (s *Snapshot) SignIns(p config.Phase) []proxy.SignIn {
	var out []proxy.SignIn
	// Hand over every sign-in that runs
	for _, o := range s.running(p) {
		out = append(out, proxy.SignIn{Name: o.Name, Token: o.Token, Revoke: o.Revoke, Keys: o.Keys, Passthrough: o.Passthrough})
	}
	return out
}

// modes hands back how each of the home's sign-ins runs: with stand-ins, its tokens passing through, or off.
func (s *Snapshot) modes() map[string]grants.Mode {
	out := map[string]grants.Mode{}
	// Name the mode of every sign-in
	for _, o := range s.oauth {
		// Name the mode the sign-in's fields set
		switch {
		case !o.Active():
			out[o.Name] = grants.Off
		case o.Passthrough:
			out[o.Name] = grants.Passthrough
		default:
			out[o.Name] = grants.Protected
		}
	}
	return out
}

// Rule hands back the entry of the phase's open allowlist that lets the host through on the port over the network.
func (s *Snapshot) Rule(p config.Phase, network, host string, port int) (string, bool) {
	return s.open(p, time.Now()).Rule(p, network, host, port)
}

// NameRule hands back the entry of the phase's open allowlist that holds the name.
func (s *Snapshot) NameRule(p config.Phase, name string) (string, bool) {
	return s.open(p, time.Now()).NameRule(p, name)
}

// Secrets hands back the secrets the phase's open entry the rule names binds for that phase, the entry that lets a host through, each
// with the sites it names, or the header while it leaves them empty, and with its rules and its end. A binding whose
// end has come is handed over too, so the proxy turns its marker away and names the end.
func (s *Snapshot) Secrets(p config.Phase, rule string) []proxy.Secret {
	now := time.Now()
	h, _ := s.open(p, now).Find(rule)
	var out []proxy.Secret
	// Hand over every binding the proxy takes for the phase
	for _, b := range s.bindings(p, h) {
		o, signIn := s.signIn(b.Name)
		until, _ := time.Parse(config.EndTimeLayout, b.Expires)
		value, _ := s.store.Value(b.Name)
		sites := b.Inject
		// Swap the secret into the header while the binding leaves its sites empty
		if len(sites) == 0 {
			sites = []string{proxy.Header}
		}
		out = append(out, proxy.Secret{Name: b.Name, Value: value, Sites: sites, Methods: b.Methods, Paths: b.Paths, Ports: b.Ports, Protocol: b.Protocol, Exchange: b.Exchange, Until: until, SignIn: signIn, Passthrough: o.Passthrough})
	}
	return out
}

// bindings hands back the bindings of a host the proxy takes in a phase: each for the phase alone, so each phase's proxy
// holds its own secrets, and none of a sign-in that is off, so the host's other secrets go as before.
func (s *Snapshot) bindings(p config.Phase, h config.Host) []config.Binding {
	var out []config.Binding
	// Take every binding for the phase
	for _, b := range h.Secrets {
		o, signIn := s.signIn(b.Name)
		// Take a binding for the phase, unless it binds a sign-in that is off
		if b.Serves(p) && (!signIn || o.Active()) {
			out = append(out, b)
		}
	}
	return out
}

// Pins hands back the hashes of the keys the phase's open entry the rule names takes its host by, none where it trusts
// the proxy's CAs.
func (s *Snapshot) Pins(p config.Phase, rule string) [][sha256.Size]byte {
	h, _ := s.open(p, time.Now()).Find(rule)
	var out [][sha256.Size]byte
	// Read the hash of every pin the entry holds, each checked as the settings loaded
	for _, pin := range h.Pins {
		// Take a pin that reads as a hash
		if sum, err := config.ParsePin(pin); err == nil {
			out = append(out, sum)
		}
	}
	return out
}

// Keys hands back the keys the home binds.
func (s *Snapshot) Keys() []config.Key {
	return s.keys
}

// signIn hands back the sign-in a name names, and reports whether it names one.
func (s *Snapshot) signIn(name string) (config.OAuth, bool) {
	i := slices.IndexFunc(s.oauth, func(o config.OAuth) bool { return o.Name == name })
	// Report a name no sign-in carries
	if i < 0 {
		return config.OAuth{}, false
	}
	return s.oauth[i], true
}

// OCSF reports whether the home's settings ask for every decision as an OCSF event in the audit file.
func (s *Snapshot) OCSF() bool {
	return s.ocsf
}

// Package service serves the cage's connections from a home's own files: it keeps a live view of the allowlist and
// the secrets, and runs the proxy and the DNS behind the relay with it.
package service

import (
	"log/slog"
	"path/filepath"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/proxy"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
)

// Files names the home's files the service reads.
type Files struct {
	// Config is the home's allowlist, o3s.json in the home's folder.
	Config string
	// Secrets is the file that holds the real values of the secrets.
	Secrets string
}

// Snapshot is one consistent read of the allowlist and the secrets.
type Snapshot struct {
	hosts []config.Host
	keys  []config.Key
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
	s.hosts, s.keys, s.ocsf = c.Hosts, c.Keys, c.OCSF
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
	return c
}

// Rule hands back the entry of the phase's open allowlist that lets the host through on the port over the network.
func (s *Snapshot) Rule(p config.Phase, network, host string, port int) (string, bool) {
	return s.open(p, time.Now()).Rule(p, network, host, port)
}

// NameRule hands back the entry of the phase's open allowlist that holds the name.
func (s *Snapshot) NameRule(p config.Phase, name string) (string, bool) {
	return s.open(p, time.Now()).NameRule(p, name)
}

// Secrets hands back the secrets the phase's open entry the rule names binds, the entry that lets a host through, each
// with the sites it names, or the header while it leaves them empty, and with its rules and its end. A binding whose
// end has come is handed over too, so the proxy turns its marker away and names the end.
func (s *Snapshot) Secrets(p config.Phase, rule string) []proxy.Secret {
	now := time.Now()
	h, _ := s.open(p, now).Find(rule)
	var out []proxy.Secret
	// Hand over every binding the entry holds
	for _, b := range h.Secrets {
		until, _ := time.Parse(config.EndTimeLayout, b.Expires)
		value, _ := s.store.Value(b.Name)
		sites := b.Inject
		// Swap the secret into the header while the binding leaves its sites empty
		if len(sites) == 0 {
			sites = []string{proxy.Header}
		}
		out = append(out, proxy.Secret{Name: b.Name, Value: value, Sites: sites, Methods: b.Methods, Paths: b.Paths, Ports: b.Ports, Exchange: b.Exchange, Until: until})
	}
	return out
}

// Keys hands back the keys the home binds.
func (s *Snapshot) Keys() []config.Key {
	return s.keys
}

// OCSF reports whether the home's settings ask for every decision as an OCSF event in the audit file.
func (s *Snapshot) OCSF() bool {
	return s.ocsf
}

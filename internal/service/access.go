package service

import (
	"time"

	"github.com/agentic-software-engineers/o3s/internal/access"
	"github.com/agentic-software-engineers/o3s/internal/blocked"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/grants"
	"github.com/agentic-software-engineers/o3s/internal/tokenscopes"
)

// Access hands back what the latest snapshot lets the cage do at the moment given, with what the grants the home holds
// and the secrets the forge named scopes for may do at that moment. A grants file that fails to read leaves every
// sign-in signed out, and a record of scopes that fails to read leaves every scope unknown, each with a log line.
func (l *Live) Access(now time.Time) access.Access {
	held, err := grants.Newest(l.files.Grants)
	// Name a grants file that fails to read
	if err != nil {
		l.log.Error("grants unreadable, listing every sign-in signed out", "err", err)
	}
	seen, err := tokenscopes.Read(l.files.Scopes)
	// Name a record of scopes that fails to read
	if err != nil {
		l.log.Error("scopes unreadable, listing every scope unknown", "err", err)
	}
	return l.latest().Access(now, held, seen)
}

// Access hands back what the snapshot lets the cage do at the moment given: every host open in each phase, the
// endpoints of the sign-ins that run among them, each with the secrets the proxy injects there and whose end is still
// ahead, then every sign-in with what the grant the home holds for it may do, and every other secret among them with
// the scopes each host named for it.
func (s *Snapshot) Access(now time.Time, held map[string]grants.Held, seen []tokenscopes.Seen) access.Access {
	out := access.Access{Reach: []access.Reach{}, SignIns: []access.SignIn{}, Secrets: []access.Secret{}, Keys: []access.Key{}, Blocked: []blocked.Name{}, FromMachine: []access.Forward{}, Widen: []access.Widening{}}
	// Read each phase, the run before the build
	for _, p := range []config.Phase{config.Run, config.Build} {
		// List every host the phase's open allowlist holds
		for _, h := range s.open(p, now).Hosts {
			out.Reach = append(out.Reach, access.Reach{Phase: p, Host: h.Name, Ports: h.Ports, UDP: h.UDP, Secrets: s.injected(p, h, now), Pinned: len(h.Pins) > 0, Until: h.Expires, NeededBy: h.Reasons(p)})
		}
	}
	// List every sign-in, in the order the settings hold them
	for _, o := range s.oauth {
		g, signedIn := held[o.Name]
		out.SignIns = append(out.SignIns, access.SignIn{Name: o.Name, StandIns: o.StandIns(), Passthrough: o.Passthrough, SignedIn: signedIn, Scopes: g.Scopes, ScopesNamed: g.Named})
	}
	listed := map[string]bool{}
	// List every secret the proxy injects once, in the order the cage reaches them
	for _, r := range out.Reach {
		// List each secret of the host, a sign-in's binding and one listed already left out
		for _, name := range r.Secrets {
			// Leave out a sign-in and a secret listed already
			if _, signIn := s.signIn(name); signIn || listed[name] {
				continue
			}
			listed[name] = true
			out.Secrets = append(out.Secrets, secretScopes(name, seen)...)
		}
	}
	return out
}

// injected names the secrets the proxy injects on a host's requests in a phase at the moment given: every binding the
// proxy takes for the phase whose end is still ahead.
func (s *Snapshot) injected(p config.Phase, h config.Host, now time.Time) []string {
	var out []string
	// Name every binding the proxy takes that has yet to end
	for _, b := range s.bindings(p, h) {
		// Name a binding whose end is still ahead
		if !b.Expired(now) {
			out = append(out, b.Name)
		}
	}
	return out
}

// secretScopes lists a secret with the scopes each host named for it, by host, or alone where none named any yet.
func secretScopes(name string, seen []tokenscopes.Seen) []access.Secret {
	var out []access.Secret
	// Take the scopes every host named for the secret
	for _, s := range seen {
		// Take an entry of the secret
		if s.Name == name {
			out = append(out, access.Secret{Name: name, Host: s.Host, Scopes: s.Scopes(), Since: s.Since})
		}
	}
	// List the secret alone where no host named its scopes yet
	if len(out) == 0 {
		out = append(out, access.Secret{Name: name})
	}
	return out
}

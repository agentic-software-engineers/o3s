package service

import (
	"net/url"
	"slices"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/access"
	"github.com/agentic-software-engineers/o3s/internal/blocked"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/grants"
	"github.com/agentic-software-engineers/o3s/internal/rights"
	"github.com/agentic-software-engineers/o3s/internal/tokenscopes"
)

// Access hands back what the latest snapshot lets the cage do at the moment given, with what the grants the home holds
// and the secrets the forge named scopes for or the host read rights of may do at that moment. A grants file that
// fails to read leaves every sign-in signed out, and a record of scopes or rights that fails to read leaves what it
// holds unknown, each with a log line.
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
	read, err := rights.Load(l.files.Rights)
	// Name a record of rights that fails to read
	if err != nil {
		l.log.Error("rights unreadable, listing every secret by its scopes alone", "err", err)
	}
	return l.latest().Access(now, held, seen, read)
}

// Access hands back what the snapshot lets the cage do at the moment given: every host open in each phase, the
// endpoints of the sign-ins that run among them, each with the secrets the proxy injects there and whose end is still
// ahead, then every sign-in with what the grant the home holds for it may do, and every other secret among them with
// the rights it holds, beside the ones beyond what the features declare they need.
func (s *Snapshot) Access(now time.Time, held map[string]grants.Held, seen []tokenscopes.Seen, read map[string]rights.Rights) access.Access {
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
			out.Secrets = append(out.Secrets, s.secretRights(name, seen, read)...)
			s.dated(out.Secrets, name, read[name])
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

// secretRights lists a secret with the rights it holds, as the later of two reads names them: the scopes each host
// named for it, by host, or the host's own read as the secret was stored. Each row names the rights beyond what the
// features declare they need, and a secret neither read reached yet stands alone.
func (s *Snapshot) secretRights(name string, seen []tokenscopes.Seen, read map[string]rights.Rights) []access.Secret {
	need, endpoint, declared := s.needed(name)
	// beyond names the rights held beyond the declared need, and none where no feature declares one to measure against
	beyond := func(held []string) []string {
		// Measure nothing where no feature declares a need
		if !declared {
			return nil
		}
		return rights.Beyond(held, need)
	}
	var out []access.Secret
	var latest time.Time
	// Take the scopes every host named for the secret, each a classic token's
	for _, e := range seen {
		// Take an entry of the secret
		if e.Name == name {
			out = append(out, access.Secret{Name: name, Kind: access.Classic, Host: e.Host, Scopes: e.Scopes(), Since: e.Since, More: beyond(e.Scopes()), Declared: declared})
			// Keep the latest moment a host named scopes
			if e.Since.After(latest) {
				latest = e.Since
			}
		}
	}
	r, held := read[name]
	// Take the host's own read where it came after every host named scopes
	if held && (len(out) == 0 || r.Read.After(latest)) {
		// Name a token whose rights stay out of reach with the page that lists them
		if r.Unknown {
			return []access.Secret{{Name: name, Kind: string(r.Kind), Link: r.Link, Declared: declared}}
		}
		return []access.Secret{{Name: name, Kind: string(r.Kind), Host: endpoint, Scopes: r.Rights, Since: r.Read, More: beyond(r.Rights), Declared: declared}}
	}
	// List the secret alone where neither read reached it yet
	if len(out) == 0 {
		out = append(out, access.Secret{Name: name})
	}
	return out
}

// dated gives every row of a secret its end: the one the home names, or else the one the host's read of its rights
// found.
func (s *Snapshot) dated(rows []access.Secret, name string, read rights.Rights) {
	end := s.ends[name].Expires
	// Take the end the read found where the home names none
	if end == "" && !read.Expires.IsZero() {
		end = config.EndTime(read.Expires)
	}
	// Date every row of the secret
	for i := range rows {
		// Date a row of the secret
		if rows[i].Name == name {
			rows[i].Expires = end
		}
	}
}

// needed names the rights the features declare a secret needs and the host their read asks, and reports whether any
// feature declares a need, the host empty where none declares a read.
func (s *Snapshot) needed(name string) ([]string, string, bool) {
	i := slices.IndexFunc(s.rights, func(r config.Rights) bool { return r.Name == name })
	// Name no needs where no feature declares the secret's rights
	if i < 0 {
		return nil, "", false
	}
	r := s.rights[i]
	u, err := url.Parse(r.Read)
	// Name no host for a read that fails to parse
	if err != nil {
		return r.Needed(), "", true
	}
	return r.Needed(), u.Hostname(), true
}

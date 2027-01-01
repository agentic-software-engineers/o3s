package service

import (
	"time"

	"github.com/agentic-software-engineers/o3s/internal/access"
	"github.com/agentic-software-engineers/o3s/internal/config"
)

// Access hands back what the latest snapshot lets the cage do at the moment given.
func (l *Live) Access(now time.Time) access.Access {
	return l.latest().Access(now)
}

// Access hands back what the snapshot lets the cage do at the moment given: every host open in each phase, the
// endpoints of the sign-ins that run among them, each with the secrets the proxy injects there and whose end is still
// ahead.
func (s *Snapshot) Access(now time.Time) access.Access {
	out := access.Access{Reach: []access.Reach{}}
	// Read each phase, the run before the build
	for _, p := range []config.Phase{config.Run, config.Build} {
		// List every host the phase's open allowlist holds
		for _, h := range s.open(p, now).Hosts {
			out.Reach = append(out.Reach, access.Reach{Phase: p, Host: h.Name, Ports: h.Ports, UDP: h.UDP, Secrets: s.injected(p, h, now), Pinned: len(h.Pins) > 0, Until: h.Expires, NeededBy: h.Reasons(p)})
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

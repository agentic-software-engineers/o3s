// Package access describes what a home's live policy lets its cage do, as the host process reads it for the one who
// asks.
package access

import "github.com/agentic-software-engineers/o3s/internal/config"

// Access is what the live policy lets the cage do, as the proxy and the DNS follow it at the moment of the read.
type Access struct {
	// Reach lists every host the cage reaches, the ones it runs with first and the ones its image builds with next.
	Reach []Reach `json:"reach"`
}

// Reach is one host the proxy lets the cage reach in a phase, with the secrets it injects there by name.
type Reach struct {
	Phase config.Phase `json:"phase"`
	Host  string       `json:"host"`
	Ports []int        `json:"ports"`
	// UDP marks a host whose ports take datagrams as well as streams.
	UDP bool `json:"udp,omitempty"`
	// Secrets name the secrets the proxy injects on the host's requests, their values staying with the proxy.
	Secrets []string `json:"secrets,omitempty"`
	// Pinned marks a host the proxy holds to the keys the entry names, on top of the checks of its CAs.
	Pinned bool `json:"pinned,omitempty"`
	// Until is when the host closes, in UTC with whole seconds, and empty for a host that stays open.
	Until string `json:"until,omitempty"`
	// NeededBy names who needs the host in the phase: the user, o3s for its own tools, or a feature by its id.
	NeededBy []string `json:"neededBy,omitempty"`
}

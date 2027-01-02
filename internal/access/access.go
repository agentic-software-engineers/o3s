// Package access describes what a home's live policy lets its cage do, as the host process reads it for the one who
// asks.
package access

import (
	"time"

	"github.com/agentic-software-engineers/o3s/internal/config"
)

// Access is what the live policy lets the cage do, as the proxy and the DNS follow it at the moment of the read.
type Access struct {
	// Reach lists every host the cage reaches, the ones it runs with first and the ones its image builds with next.
	Reach []Reach `json:"reach"`
	// SignIns lists the home's sign-ins, how each runs and what its newest grant may do.
	SignIns []SignIn `json:"signIns"`
	// Secrets lists every secret the proxy injects, apart from the sign-ins, with what the forge says it may do.
	Secrets []Secret `json:"secrets"`
	// Widen lists every feature that widens the built cage, and is null for a cage that stays unread or is yet to be
	// built, whose features may widen it.
	Widen []Widening `json:"widen"`
}

// Secret is a secret the proxy injects, with the scopes a host named for it in an answer to a request that carried it,
// which stay unknown until its first use.
type Secret struct {
	Name string `json:"name"`
	// Host is the host that named the scopes, and empty while none named any.
	Host string `json:"host,omitempty"`
	// Scopes are what the secret may do, as the forge named them last.
	Scopes []string `json:"scopes,omitempty"`
	// Since is when the forge first named these scopes, and zero while it named none.
	Since time.Time `json:"since,omitzero"`
}

// SignIn is one of the home's sign-ins: how it runs, whether it holds a grant, and what that grant may do.
type SignIn struct {
	Name string `json:"name"`
	// StandIns marks a sign-in whose real tokens stay on the host while the cage holds stand-ins.
	StandIns bool `json:"standIns"`
	// Passthrough marks a sign-in whose real tokens the user lets into the cage.
	Passthrough bool `json:"passthrough,omitempty"`
	// SignedIn marks a sign-in whose grant the host holds.
	SignedIn bool `json:"signedIn,omitempty"`
	// Scopes are what the grant may do, as its token endpoint named them.
	Scopes []string `json:"scopes,omitempty"`
	// ScopesNamed marks scopes the token endpoint named, the scopes of a grant whose answer names none staying unknown.
	ScopesNamed bool `json:"scopesNamed,omitempty"`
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

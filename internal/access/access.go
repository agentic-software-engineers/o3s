// Package access describes what a home's live policy lets its cage do, as the host process reads it for the one who
// asks.
package access

import (
	"time"

	"github.com/agentic-software-engineers/o3s/internal/blocked"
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
	// Keys lists every key the cage's SSH agent signs with, with what it logs in to and signs and the windows open.
	Keys []Key `json:"keys"`
	// Blocked lists the names the firewall refused lately, the most recent first.
	Blocked []blocked.Name `json:"blocked"`
	// FromMachine lists what this machine hands the running cage: the engine's mounts and what the editor forwards.
	FromMachine []Forward `json:"fromMachine"`
	// Widen lists every installed feature that lifts a limit of the cage, the home's own devcontainer.json among them
	// where it lifts one, and is null for a cage that stays unread or is
	// yet to be built, whose features may lift some.
	Widen []Widening `json:"widen"`
}

// The kinds of token a secret holds, each read its own way: a classic token by the scopes a forge names in its
// answers, an app's installation token by the rights its token response grants, and a fine-grained token not at all.
const (
	Classic     = "classic"
	App         = "app"
	FineGrained = "fine-grained"
)

// Key is a key the cage's SSH agent signs with: its kind, the hosts it logs in to, the namespaces it signs in, and the
// windows open for it now.
type Key struct {
	Name         string         `json:"name"`
	Kind         config.KeyKind `json:"kind"`
	Destinations []string       `json:"destinations,omitempty"`
	Namespaces   []string       `json:"namespaces,omitempty"`
	Open         []Window       `json:"open,omitempty"`
}

// Window is a key's window open toward a destination or in a namespace until its end.
type Window struct {
	Target string    `json:"target"`
	Until  time.Time `json:"until"`
}

// The ways this machine hands the cage something: a folder read-only or to write in, or something forwarded.
const (
	ReadOnly  = "read-only"
	ReadWrite = "read-write"
	Forwarded = "forwarded"
	// Refused is what the cage's side turns away when the editor asks to forward it.
	Refused = "refused"
	// KeptOut is what the editor could hand the cage and the cage's setup keeps out.
	KeptOut = "kept out"
)

// Engine names the engine's mounts as the way this machine hands the cage a folder.
const Engine = "engine"

// Forward is one thing this machine hands the running cage: a folder or what an editor forwards, how, and the way it
// comes in, the engine or the editor by its name.
type Forward struct {
	What string `json:"what"`
	Mode string `json:"mode"`
	Via  string `json:"via"`
	// Issue names the issue that tracks a forward o3s is yet to close, and stays empty for one that stays.
	Issue string `json:"issue,omitempty"`
}

// Widening is an installed feature that lifts limits of the cage, as its metadata sets them, with each mount as
// docker's --mount takes it.
type Widening struct {
	// Feature is the feature's id, or Home or Image for what widens the cage beside its features.
	Feature     string   `json:"feature"`
	Privileged  bool     `json:"privileged,omitempty"`
	CapAdd      []string `json:"capAdd,omitempty"`
	SecurityOpt []string `json:"securityOpt,omitempty"`
	Mounts      []string `json:"mounts,omitempty"`
}

// Secret is a secret the proxy injects, with the scopes a host named for it in an answer to a request that carried it,
// which stay unknown until its first use.
type Secret struct {
	Name string `json:"name"`
	// Kind is the kind of token the secret holds, and empty while it stays unknown.
	Kind string `json:"kind,omitempty"`
	// Host is the host that named the scopes, and empty while none named any.
	Host string `json:"host,omitempty"`
	// Scopes are what the secret may do, as the forge named them last.
	Scopes []string `json:"scopes,omitempty"`
	// Since is when the forge first named these scopes, and zero while it named none.
	Since time.Time `json:"since,omitzero"`
	// More are the scopes the secret holds beyond what the installed features declare they need.
	More []string `json:"more,omitempty"`
	// Link is the page that lists the rights of a token whose rights stay out of the host's reach.
	Link string `json:"link,omitempty"`
	// Declared marks a secret an installed feature declares the rights it needs of, which More is measured against.
	Declared bool `json:"declared,omitempty"`
	// Expires is when the secret ends, as the home names it or else as the host's read of its rights found it, and
	// empty where neither names an end.
	Expires string `json:"expires,omitempty"`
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

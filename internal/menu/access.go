package menu

import (
	"strings"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/access"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/words"
)

// ReachHeader labels a row of what the cage reaches.
var ReachHeader = []string{"HOST", "PORTS", "PHASE", "SECRETS", "CLOSES", "NEEDED BY"}

// ReachRow is how a host the cage reaches shows in a row: its ports, the phase, the secrets the proxy injects there by
// name, when it closes, and who needs it.
func ReachRow(r access.Reach, now time.Time) []Cell {
	return []Cell{
		{Value: config.JoinPorts(r.Ports)},
		{Value: string(r.Phase)},
		{Value: words.Or(strings.Join(r.Secrets, ", "), none)},
		{Value: words.Or(config.Until(r.Until, now), "for good")},
		{Value: strings.Join(r.NeededBy, ", ")},
	}
}

// SignInAccessHeader labels a row of a sign-in and what its grant may do.
var SignInAccessHeader = []string{"SIGN-IN", "STATE", "SCOPES"}

// unknown stands for scopes the host has no word of.
const unknown = "unknown"

// SignInAccessRow is how a sign-in shows in a row of the access: its state and what its grant may do.
func SignInAccessRow(s access.SignIn) []Cell {
	state := SignIn{Name: s.Name, StandIns: s.StandIns, Passthrough: s.Passthrough, SignedIn: s.SignedIn}.State()
	return []Cell{{State: state}, {Value: grantScopes(s)}}
}

// grantScopes names what a sign-in's grant may do: unknown where its tokens pass through unkept or its token endpoint
// named no scopes, none where the host holds no grant, and the scopes its token endpoint named otherwise.
func grantScopes(s access.SignIn) string {
	// Name the scopes by what the host knows of the grant
	switch {
	case s.Passthrough:
		return unknown
	case !s.SignedIn:
		return none
	case !s.ScopesNamed:
		return unknown
	}
	return words.Or(strings.Join(s.Scopes, ", "), none)
}

// SecretAccessHeader labels a row of a secret and what the forge says it may do.
var SecretAccessHeader = []string{"SECRET", "HOST", "SCOPES", "SINCE"}

// untilFirstUse stands for the scopes of a secret the forge is yet to name, which it names in its answer to the first
// request that carries the secret.
const untilFirstUse = "unknown until first use"

// SecretAccessRow is how a secret shows in a row of the access: the host that named its scopes, the scopes and since
// when, or that they stay unknown until its first use.
func SecretAccessRow(s access.Secret, now time.Time) []Cell {
	// Name a secret no host named scopes for yet
	if s.Since.IsZero() {
		return []Cell{{Value: none}, {Value: untilFirstUse}, {Value: "not yet"}}
	}
	return []Cell{{Value: s.Host}, {Value: words.Or(strings.Join(s.Scopes, ", "), none)}, {Value: ago(s.Since, now)}}
}

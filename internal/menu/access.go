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
	r := signInRights(s)
	return []Cell{r.State, r.Scopes}
}

// rights are the cells that say what a secret or a sign-in lets the cage do, each by its name, so every place that
// shows them shows the same.
type rights struct {
	// Host is the host that named the scopes, State is whether a sign-in is at hand, Scopes are what the token may do,
	// Since is when a host named them, and More are the scopes beyond what the features declare.
	Host, State, Scopes, Since, More Cell
}

// signInRights is what a sign-in lets the cage do: its state and what its grant may do.
func signInRights(s access.SignIn) rights {
	state := SignIn{Name: s.Name, StandIns: s.StandIns, Passthrough: s.Passthrough, SignedIn: s.SignedIn}.State()
	return rights{State: Cell{State: state}, Scopes: Cell{Value: grantScopes(s)}}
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

// SecretAccessHeader labels a row of a secret, what the forge says it may do, and what it may do beyond the features'
// needs.
var SecretAccessHeader = []string{"SECRET", "HOST", "SCOPES", "SINCE", "MORE"}

// untilFirstUse stands for the scopes of a secret the forge is yet to name, which it names in its answer to the first
// request that carries the secret.
const untilFirstUse = "unknown until first use"

// SecretAccessRow is how a secret shows in a row of the access: the host that named its scopes, the scopes and since
// when, or that they stay unknown until its first use or out of reach with the page that lists them, and the scopes
// it holds beyond what the features declare.
func SecretAccessRow(s access.Secret, now time.Time) []Cell {
	r := secretRights(s, now)
	return []Cell{r.Host, r.Scopes, r.Since, r.More}
}

// secretRights is what a secret lets the cage do: the host that named its scopes, the scopes and since when, and the
// scopes beyond what the features declare, each unknown where the host has no word of it.
func secretRights(s access.Secret, now time.Time) rights {
	// Name the rights of a token out of the host's reach unknown, with the page that lists them where it has one
	if s.Kind == access.FineGrained {
		scopes := unknown
		// Name the page the forge lists the rights on
		if s.Link != "" {
			scopes += ", see " + s.Link
		}
		return rights{Host: Cell{Value: none}, Scopes: Cell{Value: scopes}, Since: Cell{Value: "not yet"}, More: Cell{Value: unknown}}
	}
	// Name a secret no host named scopes for yet
	if s.Since.IsZero() {
		return rights{Host: Cell{Value: none}, Scopes: Cell{Value: untilFirstUse}, Since: Cell{Value: "not yet"}, More: Cell{Value: unknown}}
	}
	return rights{Host: Cell{Value: s.Host}, Scopes: Cell{Value: words.Or(strings.Join(s.Scopes, ", "), none)}, Since: Cell{Value: ago(s.Since, now)}, More: Cell{Value: words.Or(strings.Join(s.More, ", "), none)}}
}

// KeyAccessHeader labels a row of a key the cage's SSH agent signs with.
var KeyAccessHeader = []string{"KEY", "KIND", "DESTINATIONS", "NAMESPACES", "OPEN"}

// KeyAccessRow is how a key shows in a row of the access: its kind, the hosts it logs in to, the namespaces it signs
// in, and each window open for it with the clock time it closes at.
func KeyAccessRow(k access.Key, now time.Time) []Cell {
	open := make([]string, len(k.Open))
	// Name each window with its end
	for i, w := range k.Open {
		open[i] = w.Target + " until " + config.ClosesAt(config.EndTime(w.Until), now)
	}
	return []Cell{
		{Value: string(k.Kind)},
		{Value: words.Or(strings.Join(k.Destinations, ", "), none)},
		{Value: words.Or(strings.Join(k.Namespaces, ", "), none)},
		{Value: words.Or(strings.Join(open, ", "), none)},
	}
}

// BlockedAccessHeader labels a row of a name the firewall refused.
var BlockedAccessHeader = []string{"BLOCKED", "ATTEMPTS", "LAST SEEN"}

// ForwardHeader labels a row of what this machine hands the cage.
var ForwardHeader = []string{"FROM THIS MACHINE", "MODE", "VIA", "ISSUE"}

// ForwardRow is how a thing this machine hands the cage shows in a row: how, the way it comes in, and the issue that
// tracks it.
func ForwardRow(f access.Forward) []Cell {
	return []Cell{{Value: f.Mode}, {Value: f.Via}, {Value: words.Or(f.Issue, none)}}
}

// WideningHeader labels a row of a feature that lifts limits of the cage.
var WideningHeader = []string{"FEATURE", "WIDENS"}

// WideningRow is how a feature that lifts limits of the cage shows in a row: every limit it lifts, privileges first,
// then the capabilities it adds, the security options it sets and the mounts it takes.
func WideningRow(w access.Widening) []Cell {
	var parts []string
	// Name full privileges first
	if w.Privileged {
		parts = append(parts, "privileged")
	}
	// Name every capability the feature adds
	for _, c := range w.CapAdd {
		parts = append(parts, "cap "+c)
	}
	parts = append(parts, w.SecurityOpt...)
	// Name every mount the feature takes
	for _, m := range w.Mounts {
		parts = append(parts, "mount "+m)
	}
	return []Cell{{Value: strings.Join(parts, ", ")}}
}

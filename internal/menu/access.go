package menu

import (
	"strings"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/access"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/status"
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

// SignInAccessRow is how a sign-in shows in a row of the access: its state and what its grant may do.
func SignInAccessRow(s access.SignIn) []Cell {
	state := SignIn{Name: s.Name, StandIns: s.StandIns, Passthrough: s.Passthrough, SignedIn: s.SignedIn}.State()
	return []Cell{{State: state}, grantScopes(s)}
}

// grantScopes names what a sign-in's grant may do: unknown where its tokens pass through unkept or its token endpoint
// named no scopes, none where the host holds no grant, and the scopes its token endpoint named otherwise.
func grantScopes(s access.SignIn) Cell {
	// Name the scopes by what the host knows of the grant
	switch {
	case s.Passthrough:
		return Cell{State: status.Unknown}
	case !s.SignedIn:
		return Cell{Value: none}
	case !s.ScopesNamed:
		return Cell{State: status.Unknown}
	}
	return Cell{Value: words.Or(strings.Join(s.Scopes, ", "), none)}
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
	// Name the rights of a token out of the host's reach unknown, with the page that lists them where it has one
	if s.Kind == access.FineGrained {
		rights := Cell{State: status.Unknown}
		// Name the page the forge lists the rights on
		if s.Link != "" {
			rights.Value = "see " + s.Link
		}
		return []Cell{{Value: none}, rights, {Value: "not yet"}, {State: status.Unknown}}
	}
	// Name a secret no host named scopes for yet
	if s.Since.IsZero() {
		return []Cell{{Value: none}, {Value: untilFirstUse}, {Value: "not yet"}, {State: status.Unknown}}
	}
	return []Cell{{Value: s.Host}, {Value: words.Or(strings.Join(s.Scopes, ", "), none)}, {Value: ago(s.Since, now)}, beyondNeed(s)}
}

// noNeed stands for the rights beyond the need of a secret no installed feature declares a need of, which leaves
// nothing to measure them against.
const noNeed = "no need declared"

// beyondNeed names the rights a secret holds beyond what the features declare they need, marked as more: none where
// the declared need covers them all, and that no need is declared where no feature declares one.
func beyondNeed(s access.Secret) Cell {
	// Name a secret without a declared need, and one whose need covers every right it holds
	switch {
	case !s.Declared:
		return Cell{Value: noNeed}
	case len(s.More) == 0:
		return Cell{Value: none}
	}
	return Cell{Value: strings.Join(s.More, ", "), State: status.More}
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
	mode := Cell{Value: f.Mode}
	// Mark what this machine forwards into the cage
	if f.Mode == access.Forwarded {
		mode = Cell{State: status.Forwarded}
	}
	return []Cell{mode, {Value: f.Via}, {Value: words.Or(f.Issue, none)}}
}

// WideningHeader labels a row of a feature that lifts limits of the cage.
var WideningHeader = []string{"FEATURE", "PRIVILEGES", "WIDENS"}

// ForwardUnread is the row that stands for what this machine hands a cage whose engine gives no answer.
var ForwardUnread = []string{string(status.Unknown), "", "the engine gives no answer", ""}

// WideningUnread is the row that stands for the features of a cage that stays unread, which may lift limits.
var WideningUnread = []string{string(status.Unknown), string(status.Unknown), "the cage is yet to be built, or its engine gives no answer"}

// WideningRow is how a feature that lifts limits of the cage shows in a row: the privileges it runs the cage
// with, then every further limit it lifts: the capabilities it adds, the security options it sets and the mounts it
// takes.
func WideningRow(w access.Widening) []Cell {
	privileges := Cell{Value: "usual"}
	// Mark full privileges
	if w.Privileged {
		privileges = Cell{State: status.Privileged}
	}
	var parts []string
	// Name every capability the feature adds
	for _, c := range w.CapAdd {
		parts = append(parts, "cap "+c)
	}
	parts = append(parts, w.SecurityOpt...)
	// Name every mount the feature takes
	for _, m := range w.Mounts {
		parts = append(parts, "mount "+mountWords(m))
	}
	return []Cell{privileges, {Value: words.Or(strings.Join(parts, ", "), none)}}
}

// mountWords names a mount in docker's --mount form by what it brings and where: a folder by its path, and a volume or
// another kind by the kind. A mount without a target reads as it is written.
func mountWords(mount string) string {
	fields := map[string]string{}
	// Read each field under the one name docker's own words give it
	for f := range strings.SplitSeq(mount, ",") {
		key, value, _ := strings.Cut(f, "=")
		// Take the short names for the long ones
		switch key {
		case "src":
			key = "source"
		case "dst", "destination":
			key = "target"
		}
		fields[key] = value
	}
	kind, source, target := words.Or(fields["type"], "volume"), fields["source"], fields["target"]
	// Name the mount by its kind
	switch {
	case target == "":
		return mount
	case kind == "bind":
		return source + " at " + target
	}
	return kind + " at " + target
}

package menu

import (
	"path"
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

// WideningHeader labels a row of a feature and what it widens.
var WideningHeader = []string{"FEATURE", "WIDENS"}

// wideningUnread stands for what the features of a cage widen that stays unread.
const wideningUnread = "the cage is yet to be built, or its engine gives no answer"

// WideningRows are the rows of every feature that widens the cage, one that says so for a cage that stays unread, and
// none for a cage no feature widens.
func WideningRows(ws []access.Widening) [][]Cell {
	// Say so where the cage stays unread
	if ws == nil {
		return [][]Cell{{{Value: unknown}, {Value: wideningUnread}}}
	}
	rows := make([][]Cell, len(ws))
	// Take a row per feature
	for i, w := range ws {
		rows[i] = WideningRow(w)
	}
	return rows
}

// WideningRow is how a feature shows in a row of what widens the cage: its name without its store and its tag, and
// everything it widens, the full privileges marked and first.
func WideningRow(w access.Widening) []Cell {
	name := path.Base(w.Feature)
	// Cut the tag or the digest off
	if i := strings.IndexAny(name, "@:"); i > 0 {
		name = name[:i]
	}
	var widens []string
	// Mark the full privileges
	if w.Privileged {
		widens = append(widens, "privileged ! full privileges")
	}
	// Name every capability the feature adds
	for _, c := range w.CapAdd {
		widens = append(widens, "adds "+c)
	}
	// Name every security option the feature sets
	for _, o := range w.SecurityOpt {
		widens = append(widens, "sets "+o)
	}
	// Name every mount by what it brings and where
	for _, m := range w.Mounts {
		widens = append(widens, "mounts "+mountWords(m))
	}
	return []Cell{{Value: name}, {Value: strings.Join(widens, ", ")}}
}

// mountWords names a mount in docker's --mount form by what it brings and where: a folder by its path, and a volume or
// another kind by the kind. A mount without a target reads as it is written.
func mountWords(mount string) string {
	fields := map[string]string{}
	// Read each field under the one name docker's own words give it
	for _, f := range strings.SplitSeq(mount, ",") {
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
	return "a " + kind + " at " + target
}

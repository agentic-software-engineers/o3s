package cli

import (
	"context"
	"slices"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/restart"
)

// The states a part of the stack on this machine is in.
const (
	running = "running"
	stopped = "stopped"
	unknown = "unknown"
)

// part is one part of the home's stack on this machine, by its compose service, where it stands, and why it ended where
// the engine tells, such as OOMKilled.
type part struct {
	name, state, reason string
}

// shown is where the part stands, with the reason it ended where it has one.
func (p part) shown() string {
	// Name the state alone for a part without a reason
	if p.reason == "" {
		return p.state
	}
	return p.state + " (" + p.reason + ")"
}

// ended names why the cage ended, empty where it runs or ended in the ordinary way.
func (s stack) ended() string {
	// Find the cage among the parts
	for _, p := range s {
		// Name the cage's reason
		if p.name == "cage" {
			return p.reason
		}
	}
	return ""
}

// stack is where every part of the home's stack on this machine stands, read once.
type stack []part

// homeStack reads where every part of the home's stack stands: the cage, and the host process it reaches the internet
// through.
func homeStack(ctx context.Context, r homes.Record) stack {
	ids, err := restart.Containers(ctx, r.Path, "cage")
	cage := stopped
	// Name a cage whose state stays unknown
	if err != nil {
		cage = unknown
	}
	// Name a cage that runs
	if len(ids) > 0 {
		cage = running
	}
	var reason string
	// Name why a stopped cage ended, where the engine tells
	if cage == stopped {
		reason, _ = restart.Ended(ctx, r.Path, "cage")
	}
	return stack{{name: "cage", state: cage, reason: reason}, {name: "host", state: hostState(ctx, r)}}
}

// hostState reads whether the host process of a home answers.
func hostState(ctx context.Context, r homes.Record) string {
	// Name a host process that answers as running
	if _, err := hostd.GetInfo(ctx, hostd.Place{Sockets: paths.Sockets(r.Name)}.Control()); err == nil {
		return running
	}
	return stopped
}

// caged reports whether the cage itself runs.
func (s stack) caged() bool {
	return slices.Contains(s, part{name: "cage", state: running})
}

// up reports whether any part of the stack runs.
func (s stack) up() bool {
	return slices.ContainsFunc(s, func(p part) bool { return p.state == running })
}

// facts are the stack's parts as the menu shows them, each by its name.
func (s stack) facts() []menu.Fact {
	out := make([]menu.Fact, len(s))
	// Name every part with where it stands
	for i, p := range s {
		out[i] = menu.Fact{Label: strings.ToUpper(p.name[:1]) + p.name[1:], Value: p.shown()}
	}
	return out
}

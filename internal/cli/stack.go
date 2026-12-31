package cli

import (
	"context"
	"slices"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/host"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/restart"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// The states a part of the stack on this machine is in.
const (
	running = status.Running
	stopped = status.Stopped
	unknown = status.Unknown
	failed  = status.Failed
)

// sysboxRestarted names a running cage that Sysbox restarted under, which leaves sysbox-fs without the cage's state.
const sysboxRestarted = "Sysbox restarted"

// part is one part of the home's stack on this machine, by its compose service, where it stands, and why it ended where
// the engine tells, such as OOMKilled.
type part struct {
	name   string
	state  status.Word
	reason string
}

// shown is where the part stands, with the reason it ended where it has one.
func (p part) shown() string {
	// Name the state alone for a part without a reason
	if p.reason == "" {
		return string(p.state)
	}
	return string(p.state) + " (" + p.reason + ")"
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
	// Name a running cage that Sysbox restarted under
	if cage == running && restartedUnder(ctx, ids) {
		cage, reason = failed, sysboxRestarted
	}
	return stack{{name: "cage", state: cage, reason: reason}, {name: "host", state: hostState(ctx, r)}}
}

// restartedUnder reports a cage container under Sysbox that started before Sysbox's latest start, as a restart of
// Sysbox leaves sysbox-fs without the state of the containers it ran.
func restartedUnder(ctx context.Context, ids []string) bool {
	// Look at every running cage container
	for _, id := range ids {
		start, err := restart.Started(ctx, id)
		// Pass over a container that runs under another runtime or whose start stays unread
		if err != nil || start.Runtime != host.SysboxRuntime {
			continue
		}
		sysbox, err := host.SysboxStarted(ctx)
		// Name a container that started before Sysbox did
		if err == nil && sysbox.After(start.At) {
			return true
		}
	}
	return false
}

// hostState reads whether the host process of a home answers.
func hostState(ctx context.Context, r homes.Record) status.Word {
	// Name a host process that answers as running
	if _, err := hostd.GetInfo(ctx, hostd.Locate(r.Name, r.Path).Control()); err == nil {
		return running
	}
	return stopped
}

// caged reports whether the cage itself runs.
func (s stack) caged() bool {
	return slices.Contains(s, part{name: "cage", state: running})
}

// up reports whether any part of the stack runs, a cage Sysbox restarted under included.
func (s stack) up() bool {
	return slices.ContainsFunc(s, func(p part) bool { return p.state == running || p.state == failed })
}

// facts are the stack's parts as the menu shows them, each by its name with its state, and why a part ended where
// the engine tells.
func (s stack) facts() []menu.Fact {
	var out []menu.Fact
	// Name every part with where it stands
	for _, p := range s {
		name := strings.ToUpper(p.name[:1]) + p.name[1:]
		out = append(out, menu.Fact{Label: name, State: p.state})
		// Name why the part ended
		if p.reason != "" {
			out = append(out, menu.Fact{Label: name + " ended", Value: p.reason})
		}
	}
	return out
}

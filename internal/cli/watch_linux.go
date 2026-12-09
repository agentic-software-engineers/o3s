package cli

import (
	"context"
	"io"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/oom"
	"github.com/agentic-software-engineers/o3s/internal/restart"
)

// watchHere streams the counts of this system, the VM it runs in, to the writer, the cage of the home in the folder told
// apart.
func watchHere(ctx context.Context, home string, out io.Writer) error {
	return watcher(home, true).Stream(ctx, out, oom.Beat)
}

// oomWatch is the watch of the out-of-memory kills of the home in the folder: every kill in the system where the system
// is the home's VM, and the cage's alone where the home runs without its VM.
func oomWatch(home string) func(context.Context, func(oom.Kill)) error {
	c, err := config.Load(home)
	return watcher(home, err == nil && c.Isolation != config.Process).Watch
}

// watcher watches this system's cgroups, the whole system or the cage alone, and finds the cage of the home in the
// folder where the folder names one.
func watcher(home string, system bool) oom.Watcher {
	w := oom.Watcher{System: system}
	// Find the cage where the folder names a home
	if home != "" {
		w.Cage = func(ctx context.Context) (string, error) { return cageCgroup(ctx, home) }
	}
	return w
}

// cageCgroup names the cgroup of the home's running cage, empty where no cage runs.
func cageCgroup(ctx context.Context, home string) (string, error) {
	ids, err := restart.Containers(ctx, home, "cage")
	// Hand back an engine that fails to answer, or a home whose cage stands still
	if err != nil || len(ids) == 0 {
		return "", err
	}
	s, err := restart.Inspect(ctx, ids[0])
	// Hand back a state that stays unread, or a cage that stopped meanwhile
	if err != nil || s.Pid == 0 {
		return "", err
	}
	return oom.CgroupOf(s.Pid)
}

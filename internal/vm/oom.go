package vm

import (
	"context"
	"io"

	"github.com/agentic-software-engineers/o3s/internal/oom"
)

// GuestWatch is the command line of the out-of-memory watch inside a home's VM, run by the o3s the base image installs
// for the VM's user.
var GuestWatch = []string{"/home/ubuntu/.local/bin/o3s", "host", "watch"}

// Shell runs a command inside a VM with the given streams, as each driver's Exec does.
type Shell interface {
	Exec(ctx context.Context, name string, in io.Reader, out, errOut io.Writer, args ...string) error
}

// silentBeats is how many beats the guest's watch may miss before the host runs it again.
const silentBeats = 3

// FollowOOM follows the out-of-memory kills inside the VM until the context ends, running the guest's watch through
// the VM's shell and again whenever its connection ends or stays silent for a few beats, the way Kata's shim keeps one
// call for the guest's next kill open, and hands each kill to the report. The counts carry over from one connection to
// the next, so the kills while a connection was down reach the report too.
func FollowOOM(ctx context.Context, s Shell, name string, report func(oom.Kill)) {
	oom.Follow(ctx, func(ctx context.Context, out io.Writer) error {
		return s.Exec(ctx, name, nil, out, io.Discard, GuestWatch...)
	}, report, silentBeats*oom.Beat)
}

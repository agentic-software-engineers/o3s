package host

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/agentic-software-engineers/o3s/internal/need"
	"github.com/agentic-software-engineers/o3s/internal/supervise"
)

// ErrNoConfinement reports a Docker that confines the cage with neither AppArmor nor Sysbox.
var ErrNoConfinement = errors.New("the cage needs AppArmor or Sysbox")

// errAway marks a stack this machine leaves to one with Docker.
var errAway = errors.New("the stack runs with the o3s CLI on a machine with Docker")

// ProcessNeeds names what a home whose stack runs on this machine's kernel needs: from its Docker an Engine and a
// Compose recent enough and a runtime that confines the cage, and the user's service manager for its host process.
func ProcessNeeds(ctx context.Context) []need.Need {
	return append(engineNeeds(ctx), Confinement(ctx), ServiceManager(ctx))
}

// VMNeeds names what a home whose stack runs in its VM needs: what the VM's hypervisor needs, and the user's service
// manager for its host process.
func VMNeeds(ctx context.Context, hypervisor []need.Need) []need.Need {
	return append(slices.Clone(hypervisor), ServiceManager(ctx))
}

// AwayNeeds names what a home whose stack runs on this machine's kernel needs, where this machine leaves the stack to
// one with Docker.
func AwayNeeds() []need.Need {
	return []need.Need{
		{Name: "Docker Engine", Software: true, Says: "needs Docker Engine " + minEngine + " or later: install o3s on a machine with Docker", Err: errAway},
		{Name: "Compose", Software: true, Says: "needs Compose " + minCompose + " or later: install o3s on a machine with Docker", Err: errAway},
		{Name: "Confinement", Says: "needs AppArmor or Sysbox: install o3s on a Linux machine with Docker", Err: errAway},
		{Name: "Service manager", Says: "needs the user's service manager: install o3s on a machine with Docker", Err: errAway},
	}
}

// ServiceManager names the user's service manager, which runs a home's host process, and the step that brings it up
// where it stays out of reach. It asks the manager alone and leaves what the manager holds as it is.
func ServiceManager(ctx context.Context) need.Need {
	err := supervise.Reach(ctx)
	var out *supervise.Unreachable
	// Name the step that brings up a manager out of reach, and the systems that run one elsewhere
	switch {
	case err == nil:
		return need.Need{Name: "Service manager", Met: true, Says: "your service manager answers"}
	case errors.As(err, &out):
		return need.Need{Name: "Service manager", Says: "fix: " + out.Step, Err: err}
	default:
		return need.Need{Name: "Service manager", Says: "needs the user's service manager: install o3s on Linux, macOS or Windows", Err: err}
	}
}

// Confinement names the runtime that confines the cage: Sysbox where Docker offers it, else runc under AppArmor, and
// the step that brings one where Docker offers neither.
func Confinement(ctx context.Context) need.Need {
	sysbox, err := DaemonSysbox(ctx)
	// Name the step that brings Docker where it stays out of reach
	if err != nil {
		return need.Need{Name: "Confinement", Says: "needs AppArmor or Sysbox: install or start Docker first", Err: err}
	}
	// Take Sysbox where Docker offers it
	if sysbox {
		return need.Need{Name: "Confinement", Met: true, Says: "Sysbox runtime"}
	}
	confines, err := DaemonAppArmor(ctx)
	// Hand back the error that reading the security options meets
	if err != nil {
		return need.Need{Name: "Confinement", Says: "needs AppArmor or Sysbox: install or start Docker first", Err: err}
	}
	// Take runc under AppArmor where Docker confines with it
	if confines {
		return need.Need{Name: "Confinement", Met: true, Says: "runc with AppArmor"}
	}
	return neither(ctx)
}

// NoConfinement names the step that brings the cage a confinement on a Docker that offers neither AppArmor nor Sysbox.
func NoConfinement(ctx context.Context) error {
	return neither(ctx).Err
}

// neither names the missing confinement of a Docker that offers neither AppArmor nor Sysbox, with the step that brings
// one: a VM home on Docker Desktop, whose VM runs neither, and AppArmor or Sysbox on any other Docker.
func neither(ctx context.Context) need.Need {
	step, why := "enable AppArmor in Docker, or install Sysbox", "this Docker has neither: enable AppArmor in Docker, or install Sysbox"
	// Name Docker Desktop where Docker reports it
	if desktop(ctx) {
		step, why = "Docker Desktop has neither, use a VM home", "Docker Desktop has neither: use a VM home"
	}
	return need.Need{Name: "Confinement", Says: "needs AppArmor or Sysbox: " + step, Err: fmt.Errorf("%w, and %s", ErrNoConfinement, why)}
}

// desktop reports whether Docker runs as Docker Desktop, as its own info names its operating system.
func desktop(ctx context.Context) bool {
	var system string
	return daemonInfo(ctx, "{{json .OperatingSystem}}", "operating system", &system) == nil && system == "Docker Desktop"
}

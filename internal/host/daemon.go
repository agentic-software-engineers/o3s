package host

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/size"
)

// DaemonAppArmor reports whether the Docker daemon confines containers with AppArmor, as its own security options name it.
func DaemonAppArmor(ctx context.Context) (bool, error) {
	var options []string
	// Hand back the error that reading the security options meets
	if err := daemonInfo(ctx, "{{json .SecurityOptions}}", "security options", &options); err != nil {
		return false, err
	}
	// Look for AppArmor among the options, in any case
	for _, o := range options {
		// Report a daemon that names AppArmor
		if strings.Contains(strings.ToLower(o), "apparmor") {
			return true, nil
		}
	}
	return false, nil
}

// DaemonSysbox reports whether the Docker daemon offers the Sysbox runtime, as its own runtimes name it.
func DaemonSysbox(ctx context.Context) (bool, error) {
	var runtimes map[string]json.RawMessage
	// Hand back the error that reading the runtimes meets
	if err := daemonInfo(ctx, "{{json .Runtimes}}", "runtimes", &runtimes); err != nil {
		return false, err
	}
	_, ok := runtimes[SysboxRuntime]
	return ok, nil
}

// Enforced names the cage's limits the Docker daemon enforces, as its own info reports them. Each limit needs its
// cgroup controller, which a rootless daemon holds through delegation alone.
type Enforced struct {
	CPUs   bool `json:"cpus"`
	Memory bool `json:"memory"`
	Pids   bool `json:"pids"`
}

// LimitsFormat is the format of docker info that reports, as an Enforced in JSON, which limits the daemon enforces.
const LimitsFormat = `{"cpus":{{json .CPUCfsQuota}},"memory":{{json .MemoryLimit}},"pids":{{json .PidsLimit}}}`

// DaemonLimits reports which of the cage's limits the Docker daemon enforces.
func DaemonLimits(ctx context.Context) (Enforced, error) {
	var e Enforced
	err := daemonInfo(ctx, LimitsFormat, "limits", &e)
	return e, err
}

// Apply hands back the limits the daemon enforces, each other one zero, which compose leaves unset, and names the
// ones the cage asks for and the daemon leaves out.
func (e Enforced) Apply(l size.Limits) (size.Limits, []string) {
	var unenforced []string
	// Leave out the processor limit the daemon refuses, naming it where the cage asks for one
	if !e.CPUs {
		unenforced = named(unenforced, "cpus", l.CPUs > 0)
		l.CPUs = 0
	}
	// Leave out the memory limit the daemon drops, naming it where the cage asks for one
	if !e.Memory {
		unenforced = named(unenforced, "memory", l.Memory > 0)
		l.Memory = 0
	}
	// Leave out the process limit the daemon drops, naming it where the cage asks for one
	if !e.Pids {
		unenforced = named(unenforced, "pids", l.Pids > 0)
		l.Pids = 0
	}
	return l, unenforced
}

// named adds a limit's name to the names where the cage asks for that limit.
func named(names []string, name string, asked bool) []string {
	// Add the name of a limit the cage asks for
	if asked {
		return append(names, name)
	}
	return names
}

// daemonInfo asks the Docker daemon for one part of its info, named what for its errors, and reads the JSON answer into v.
func daemonInfo(ctx context.Context, format, what string, v any) error {
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "docker", "info", "--format", format)
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	// Name a daemon out of reach
	if err != nil {
		return fmt.Errorf("ask Docker for its %s: %w: %s", what, err, strings.TrimSpace(stderr.String()))
	}
	// Hand back an answer in another shape
	if err := json.Unmarshal(bytes.TrimSpace(out), v); err != nil {
		return fmt.Errorf("read Docker's %s %q: %w", what, strings.TrimSpace(string(out)), err)
	}
	return nil
}

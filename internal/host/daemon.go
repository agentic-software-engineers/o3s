package host

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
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

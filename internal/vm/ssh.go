package vm

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/paths"
)

// SSHHost is the name the VM manager gives a VM in the SSH config it writes for the VM.
func SSHHost(name string) string {
	return "lima-" + strings.NewReplacer(".", "-", "_", "-").Replace(name)
}

// SSHConfigs names the SSH configs the VM manager writes, one in every VM's own folder, which it renews on every start.
func SSHConfigs() string {
	return filepath.Join(paths.VMs(), "*", "ssh.config")
}

// GuestHome reads the home folder of the VM's user, which holds the VM's o3s home.
func (l Lima) GuestHome(ctx context.Context, name string) (string, error) {
	out, err := l.output(ctx, "shell", name, "sh", "-c", `printf '%s' "$HOME"`)
	return strings.TrimSpace(out), err
}

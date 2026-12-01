package vm

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/paths"
)

// KeyAlias is the name the VM manager pins a VM's host key under.
func KeyAlias(name string) string {
	return "lima-" + strings.NewReplacer(".", "-", "_", "-").Replace(name)
}

// Key is the private key the VM manager gives every VM's user.
func Key() string {
	return filepath.Join(paths.VMs(), "_config", "user")
}

// KnownHosts is the file that pins a VM's host key.
func KnownHosts(name string) string {
	return filepath.Join(paths.VMs(), name, "ssh.known_hosts")
}

// SSHAddress reads the address and port the VM's SSH answers on right now, which may change with every start.
func (l Lima) SSHAddress(ctx context.Context, name string) (string, error) {
	out, err := l.output(ctx, "list", "--format={{.SSHAddress}}:{{.SSHLocalPort}}", name)
	return strings.TrimSpace(out), err
}

// GuestHome reads the home folder of the VM's user, which holds the VM's o3s home.
func (l Lima) GuestHome(ctx context.Context, name string) (string, error) {
	out, err := l.output(ctx, "shell", name, "sh", "-c", `printf '%s' "$HOME"`)
	return strings.TrimSpace(out), err
}

// GuestUser reads the name of the VM's user.
func (l Lima) GuestUser(ctx context.Context, name string) (string, error) {
	out, err := l.output(ctx, "shell", name, "id", "-un")
	return strings.TrimSpace(out), err
}

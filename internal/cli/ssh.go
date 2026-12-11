package cli

import (
	"context"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/sshconfig"
	"github.com/agentic-software-engineers/o3s/internal/sshproxy"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// newSSHProxy builds the command an SSH client runs to reach a home's VM, at the address the VM holds right now.
func newSSHProxy() *cobra.Command {
	return &cobra.Command{
		Use:    "ssh-proxy VM",
		Short:  "Carry an SSH client's connection to a home's VM",
		Hidden: true,
		Args:   usage(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			handed, err := handOver(cmd.Context(), args[0], cmd.InOrStdin(), cmd.OutOrStdout())
			// Finish once the VM's engine hands SSH the connection, or hand back its failure
			if handed || err != nil {
				return err
			}
			lima, err := vm.Manager()
			// Hand back a host that lacks the VM manager
			if err != nil {
				return err
			}
			addr, err := lima.SSHAddress(cmd.Context(), args[0])
			// Hand back a VM whose address stays unknown
			if err != nil {
				return err
			}
			return sshproxy.Relay(cmd.Context(), addr, cmd.InOrStdin(), cmd.OutOrStdout())
		},
	}
}

// sshEntry is where o3s writes the SSH entry of a VM.
func sshEntry(name string) string {
	return filepath.Join(paths.SSH(), name+".config")
}

// writeSSH writes the SSH entry of the machine's VM, which reaches it through this o3s, and makes the user's SSH config
// include every entry o3s writes.
func (m machine) writeSSH(ctx context.Context) error {
	user, err := m.lima.GuestUser(ctx, m.name)
	// Hand back a VM whose user stays unknown
	if err != nil {
		return err
	}
	self, err := os.Executable()
	// Hand back an o3s that fails to find itself
	if err != nil {
		return err
	}
	// Name the o3s behind a link by the file it links to
	if target, err := filepath.EvalSymlinks(self); err == nil {
		self = target
	}
	err = sshconfig.WriteHost(sshEntry(m.name), sshconfig.Host{
		Alias:      m.name,
		KeyAlias:   vm.KeyAlias(m.name),
		User:       user,
		Key:        vm.Key(),
		KnownHosts: vm.KnownHosts(m.name),
		Proxy:      []string{self, "ssh-proxy", m.name},
	})
	// Hand back an entry that stays unwritten
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	// Hand back a user whose folder stays unknown
	if err != nil {
		return err
	}
	return sshconfig.EnsureInclude(filepath.Join(home, ".ssh", "config"), filepath.ToSlash(filepath.Join(paths.SSH(), "*.config")))
}

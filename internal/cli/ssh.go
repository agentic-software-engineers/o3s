package cli

import (
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/sshconfig"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// newSSHProxy builds the command an SSH client runs to reach a home's VM, over the VM's vsock device.
func newSSHProxy() *cobra.Command {
	return &cobra.Command{
		Use:    "ssh-proxy VM",
		Short:  "Carry an SSH client's connection to a home's VM",
		Hidden: true,
		Args:   usage(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			return handOver(cmd.Context(), args[0], cmd.InOrStdin(), cmd.OutOrStdout())
		},
	}
}

// sshEntry is where o3s writes the SSH entry of a VM or a cage, by the name an SSH client reaches it by.
func sshEntry(name string) string {
	return filepath.Join(paths.SSH(), name+".config")
}

// writeSSH writes the SSH entry of the machine's VM, which reaches it through this o3s, and makes the user's SSH config
// include every entry o3s writes.
func (m machine) writeSSH() error {
	self, err := selfPath()
	// Hand back an o3s that fails to find itself
	if err != nil {
		return err
	}
	// Hand back an entry that stays unwritten
	if err := sshconfig.WriteHost(sshEntry(m.name), vm.SSHHost(m.name, self)); err != nil {
		return err
	}
	return includeSSHEntries()
}

// selfPath is the file of the running o3s, named by the file a link leads to, which an SSH entry runs as its proxy.
func selfPath() (string, error) {
	self, err := os.Executable()
	// Hand back an o3s that fails to find itself
	if err != nil {
		return "", err
	}
	// Name the o3s behind a link by the file it links to
	if target, err := filepath.EvalSymlinks(self); err == nil {
		self = target
	}
	return self, nil
}

// includeSSHEntries makes the user's SSH config include every entry o3s writes.
func includeSSHEntries() error {
	home, err := os.UserHomeDir()
	// Hand back a user whose folder stays unknown
	if err != nil {
		return err
	}
	return sshconfig.EnsureInclude(filepath.Join(home, ".ssh", "config"), filepath.ToSlash(filepath.Join(paths.SSH(), "*.config")))
}

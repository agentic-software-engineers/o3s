package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/cagelogs"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/release"
	"github.com/agentic-software-engineers/o3s/internal/vm"
	"github.com/agentic-software-engineers/o3s/internal/vmstate"
)

// toStdout is the folder argument that hands the logs over as a tar archive on stdout, as docker cp does with -.
const toStdout = "-"

// newCageLogs builds the command that collects the home's logs and the engine's view of its cage into a folder,
// reading alone, so the bundle shows the home as it stood.
func newCageLogs() *cobra.Command {
	return &cobra.Command{
		Use:   "logs [<folder>|-]",
		Short: "Collect the home's logs and the engine's view of its cage into a folder, or with - as a tar archive on stdout",
		Args:  usage(cobra.MaximumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			h, err := currentHome()
			// Hand back a home that stays unknown
			if err != nil {
				return err
			}
			dir, err := logsFolder(args)
			// Hand back a folder that fails to appear
			if err != nil {
				return err
			}
			// Name the folder, which a caller reads the logs from, where the logs stay in it
			if len(args) == 0 || args[0] != toStdout {
				fmt.Fprintln(cmd.OutOrStdout(), dir)
				return collectLogs(cmd, h, dir)
			}
			defer os.RemoveAll(dir)
			err = collectLogs(cmd, h, dir)
			return errors.Join(err, cagelogs.Archive(cmd.OutOrStdout(), dir))
		},
	}
}

// logsFolder makes the folder the logs go to: the one the arguments name, or a temporary one where they name none or
// ask for stdout.
func logsFolder(args []string) (string, error) {
	// Make a temporary folder where the arguments name none
	if len(args) == 0 || args[0] == toStdout {
		return os.MkdirTemp("", "o3s-cage-logs-")
	}
	return args[0], os.MkdirAll(args[0], 0o700)
}

// versionFile names the o3s that collected a folder of logs, so a reader knows which version wrote them.
const versionFile = "o3s-version.txt"

// collectLogs writes the version of this o3s, the logs o3s keeps for the home, and the engine's view of a home on this
// machine, or the logs of the home's VM and the logs the o3s there collects, each in a folder of its own, into the
// folder. A part that fails leaves the others to go on.
func collectLogs(cmd *cobra.Command, h homes.Record, dir string) error {
	state := paths.Home(h.Name)
	host := hostd.Place{State: state}
	err := errors.Join(
		os.WriteFile(filepath.Join(dir, versionFile), []byte(cmd.Root().Name()+" version "+release.Running()+"\n"), 0o600),
		cagelogs.Files(dir, cageLogPath(h.Name), host.Log(), host.Crash()))
	// Collect the logs of a home in its VM from the VM's folder and from inside the VM
	if h.Driven() {
		return errors.Join(err, machineLogs(h, filepath.Join(dir, "machine")), guestLogs(cmd, h, filepath.Join(dir, "vm")))
	}
	return errors.Join(err, cagelogs.Engine(cmd.Context(), h.Path, dir))
}

// machineLogs copies the logs the VM's engine keeps in the VM's folder on this machine, its own and its serial
// console's, which tell how far the VM came whatever state it stands in.
func machineLogs(h homes.Record, dir string) error {
	logs, err := vm.Logs(h.VM())
	// Hand back a VM folder that fails to read, or leave a folder free of logs as it is
	if err != nil || len(logs) == 0 {
		return err
	}
	// Hand back a folder for the logs that fails to appear
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return cagelogs.Files(dir, logs...)
}

// guestLogs writes the journal and the kernel's log of the home's VM, and the logs the o3s there collects, into a folder
// of their own, which keeps the VM's part, its version included, apart from this machine's.
func guestLogs(cmd *cobra.Command, h homes.Record, dir string) error {
	m, err := managed(h)
	// Hand back a VM out of reach
	if err != nil {
		return err
	}
	state, err := m.state(cmd.Context())
	// Hand back a VM whose state stays unknown
	if err != nil {
		return err
	}
	// Point a VM that stays down at what starts it, its logs kept inside
	if state != vmstate.Running {
		return notRunning(m.name, state)
	}
	// Hand back a folder for the VM's part that fails to appear
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	journal := vm.Journal(cmd.Context(), m.d, m.name, dir)
	r, w := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := cagelogs.Extract(r, dir)
		_ = r.CloseWithError(err)
		done <- err
	}()
	err = m.d.Exec(cmd.Context(), m.name, nil, w, cmd.ErrOrStderr(), m.guest("cage", "logs", toStdout)...)
	_ = w.Close()
	return errors.Join(journal, err, <-done)
}

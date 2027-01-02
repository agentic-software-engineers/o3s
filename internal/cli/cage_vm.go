package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/ide"
	"github.com/agentic-software-engineers/o3s/internal/sshconfig"
	"github.com/agentic-software-engineers/o3s/internal/vmstate"
)

// show writes where the machine's VM stands.
func (m machine) show(cmd *cobra.Command) error {
	state, err := m.state(cmd.Context())
	// Hand back a VM whose state stays unknown
	if err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "PART  STATE\nvm    %s\n", state)
	return nil
}

// start boots a finished VM where it stays down, brings up the home's host process, hands the VM the home's files, and
// has the o3s in the VM start the cage. A VM o3s init has yet to finish points at init.
func (m machine) start(cmd *cobra.Command) error {
	// Hand back a VM that stays down
	if err := m.up(cmd); err != nil {
		return err
	}
	// Hand back a host process that stays silent
	if err := hostUp(cmd, m.r); err != nil {
		return err
	}
	return m.startCage(cmd)
}

// resume boots a finished VM where it stays down, hands it the home's files, and has the o3s in the VM start the cage
// made from the home's stack as it stands, as the home's host process does at boot, the host process up already.
func (m machine) resume(cmd *cobra.Command) error {
	// Hand back a VM that stays down
	if err := m.up(cmd); err != nil {
		return err
	}
	return m.startCage(cmd, "--existing")
}

// up boots a finished VM where it stays down, and points a VM o3s init has yet to finish at init.
func (m machine) up(cmd *cobra.Command) error {
	state, err := m.state(cmd.Context())
	// Hand back a VM whose state stays unknown
	if err != nil {
		return err
	}
	// Point an unfinished or absent VM at init, which makes and finishes it
	if state == vmstate.Unfinished || state == vmstate.Absent {
		return notRunning(m.name, state)
	}
	return m.boot(cmd)
}

// startCage hands the running VM the home's files, and has the o3s in the VM start the cage with the flags given.
func (m machine) startCage(cmd *cobra.Command, flags ...string) error {
	// Hand back files that fail to reach the VM
	if err := m.push(cmd.Context()); err != nil {
		return err
	}
	// Hand back a cage that fails to come up in the VM, with the exit code of the o3s there
	if err := m.run(cmd, m.guest(append([]string{"cage", "start"}, flags...)...)...); err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "The cage runs in the VM %s\n", m.name)
	return nil
}

// rebuild hands the running VM the home's files and has the o3s in the VM rebuild the cage from them, and points a VM
// that stays down at what starts it.
func (m machine) rebuild(cmd *cobra.Command) error {
	state, err := m.state(cmd.Context())
	// Hand back a VM whose state stays unknown
	if err != nil {
		return err
	}
	// Point a VM that stays down at what starts it
	if state != vmstate.Running {
		return notRunning(m.name, state)
	}
	// Hand back files that fail to reach the VM
	if err := m.push(cmd.Context()); err != nil {
		return err
	}
	return m.run(cmd, m.guest("cage", "rebuild")...)
}

// stop stops the machine's VM.
func (m machine) stop(cmd *cobra.Command) error {
	// Hand back a VM that keeps running, in the driver's words
	if err := m.d.Stop(cmd.Context(), m.name); err != nil {
		return m.failure("stop the VM", err, homeCommand(m.r, "cage stop"))
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Stopped the VM %s\n", m.name)
	return nil
}

// remove deletes the machine's VM with its disks, the SSH entries o3s made for it and its cage, and the Docker context
// releases up to 0.9.3 made for it.
func (m machine) remove(cmd *cobra.Command) error {
	// Hand back a VM that stays, in the driver's words
	if err := m.d.Delete(cmd.Context(), m.name); err != nil {
		return m.failure("delete the VM", err, homeCommand(m.r, "cage rm"))
	}
	// Hand back an SSH entry that outlives its VM
	if err := sshconfig.RemoveHost(sshEntry(m.name)); err != nil {
		return err
	}
	// Hand back a cage's SSH entry that outlives its VM
	if err := removeCageSSH(cmd, m.r); err != nil {
		return err
	}
	// Hand back a Docker context that releases up to 0.9.3 made for the VM and that outlives it
	if err := ide.RemoveDockerContext(cmd.Context(), m.name); err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Deleted the VM %s\n", m.name)
	return nil
}

// shell opens a shell in the machine's running VM, or runs a command there, failing with the command's own exit code,
// and points a VM that stays down at the command that starts it.
func (m machine) shell(cmd *cobra.Command, args ...string) error {
	state, err := m.state(cmd.Context())
	// Hand back a VM whose state stays unknown
	if err != nil {
		return err
	}
	// Point a stopped VM at what starts it
	if state != vmstate.Running {
		return notRunning(m.name, state)
	}
	return m.run(cmd, args...)
}

// run runs a command in the machine's VM with the command's streams, failing with the command's own exit code.
func (m machine) run(cmd *cobra.Command, args ...string) error {
	return exitCode(m.d.Exec(cmd.Context(), m.name, cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr(), args...))
}

// notRunning names a VM that stays down, and what starts it: init for one it has yet to finish, cage start
// otherwise.
func notRunning(name string, state vmstate.State) error {
	// Point a VM init has yet to finish at init
	if state == vmstate.Unfinished || state == vmstate.Absent {
		return fmt.Errorf("the VM %s is %s, run o3s init to make it", name, state)
	}
	return fmt.Errorf("the VM %s is %s, start it with o3s cage start", name, state)
}

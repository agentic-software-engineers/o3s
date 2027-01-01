package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// cages is the command that names the running cage's containers in a home's VM.
var cages = []string{"docker", "ps", "-q", "--filter", "label=com.docker.compose.service=cage"}

// urgentReason names what an urgent fix of the home's current VM image mends, where the update takes the image and the
// VM boots an image below the fix, staged or not, and is empty otherwise. A mark out of reach reads as nothing urgent,
// with a warning that the urgency stays unchecked.
func urgentReason(ctx context.Context, errOut io.Writer, m machine, t targets) string {
	// Leave the VM out where the update leaves the image, or a machine home keeps it
	if !t.image || m.d == nil || leftToMachine(m.r.Engine) != nil {
		return ""
	}
	reason, err := m.d.Urgency(ctx, m.name)
	// Carry on without the urgency where it stays unchecked, saying so
	if err != nil && !errors.Is(err, vm.ErrAbsent) {
		warn(errOut, "the urgency of the VM's new image stays unchecked: %v", err)
	}
	return reason
}

// offerRestart offers a running VM whose new image carries an urgent fix a restart onto it: at once where the user
// passed restart, at a terminal once the user agrees, and otherwise by naming the command. It never restarts unasked,
// and leaves a stopped VM to its next start, which takes the image.
func offerRestart(cmd *cobra.Command, m machine, reason string, restart bool) error {
	out := cmd.OutOrStdout()
	// Leave a stopped VM to its next start
	if !m.running(cmd.Context()) {
		fmt.Fprintf(out, "The VM's new image fixes %s, and the VM takes it at its next start\n", reason)
		return nil
	}
	// Name the command where nobody is there to ask
	if !restart && !isTerminal(cmd.InOrStdin()) {
		fmt.Fprintf(out, "The VM's new image fixes %s. Restart the VM onto it with %s\n", reason, homeCommand(m.r, "update image --restart"))
		return nil
	}
	// Ask at the terminal, where the user passed no restart
	if !restart {
		fmt.Fprintf(out, "The VM's new image fixes %s. A restart stops the cage and the work that runs in it.\n", reason)
		ok, err := confirm(cmd.InOrStdin(), out, true, false, "restart the VM now")
		// Leave the VM running where the user declines or the answer fails to arrive
		if err != nil || !ok {
			fmt.Fprintf(out, "Left the VM running its image, restart it with %s\n", homeCommand(m.r, "update image --restart"))
			return err
		}
	}
	return m.restart(cmd)
}

// restart stops the machine's running VM and starts it onto the image it has staged, and starts the cage again where
// it ran before. A new image that fails to come up ends the restart with ErrRolledBack, the earlier image running again.
func (m machine) restart(cmd *cobra.Command) error {
	caged := m.caged(cmd.Context())
	// Hand back a VM that keeps running
	if err := m.stop(cmd); err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Starting the VM %s\n", m.name)
	started := m.d.Start(cmd.Context(), m.name)
	// Hand back a VM that fails to come up on either image, in the driver's words
	if started != nil && (!errors.Is(started, vm.ErrRolledBack) || !m.running(cmd.Context())) {
		return m.failure("start the VM", started)
	}
	// Start the cage again where it ran before
	if caged {
		// Hand back a host process that stays silent, or a cage that fails to come up
		if err := errors.Join(hostUp(cmd, m.r), m.startCage(cmd, "--existing")); err != nil {
			return errors.Join(started, err)
		}
	}
	return started
}

// caged reports whether the cage runs in the machine's VM.
func (m machine) caged(ctx context.Context) bool {
	var out strings.Builder
	err := m.d.Exec(ctx, m.name, nil, &out, io.Discard, cages...)
	return err == nil && strings.TrimSpace(out.String()) != ""
}

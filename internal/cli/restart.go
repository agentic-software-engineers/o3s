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

// waitingImage reads what the home's VM holds staged for its next start, where the update takes the image. A read out of
// reach counts on what the VM records alone, with a warning that the urgency stays unchecked, and an urgent fix whose
// image failed to come up on the VM before, or whose mark fails to verify, counts as none, with a warning.
func waitingImage(ctx context.Context, errOut io.Writer, m machine, t targets) vm.Waiting {
	// Leave the VM out where the update leaves the image, or a machine home keeps it
	if !t.image || m.d == nil || leftToMachine(m.r.Engine) != nil {
		return vm.Waiting{}
	}
	w, err := m.d.CheckUrgent(ctx, m.name)
	switch {
	// Name the fix the VM stays without
	case errors.Is(err, vm.ErrRejected):
		warn(errOut, "the VM stays without the urgent fix of %s, as the image that carries it failed to come up on the VM", w.Urgent)
		w.Urgent = ""
	// Carry on without a mark its signer never attested, saying so
	case errors.Is(err, vm.ErrUnattested):
		warn(errOut, "the VM's new image counts as not urgent: %v", err)
	// Carry on without the urgency where it stays unchecked, saying so
	case err != nil && !errors.Is(err, vm.ErrAbsent):
		warn(errOut, "the urgency of the VM's new image stays unchecked: %v", err)
	}
	return w
}

// leadOnto leads the VM onto the image it holds staged once the update is through. It offers the restart where the
// image brings an urgent fix or the user passed restart, names the restart where the update staged the image, and says
// that no image waits where the user passed restart and none does.
func leadOnto(cmd *cobra.Command, m machine, w vm.Waiting, swap, restart bool) error {
	out := cmd.OutOrStdout()
	switch {
	// Offer the restart onto an urgent image, or onto any staged one the user asked for
	case w.Urgent != "" || restart && !w.Since.IsZero():
		return offerRestart(cmd, m, w.Urgent, restart)
	// Say why the restart the user asked for stays away
	case restart:
		fmt.Fprintln(out, "The VM holds no new image to restart onto, so it keeps running as it is")
	// Name the restart that boots the VM's new image
	case swap:
		fmt.Fprintf(out, "The VM %s boots its new image at its next start, keeping the home's disk and projects and dropping changes made to its system outside them. Restart it with o3s cage stop and o3s cage start\n", m.name)
	}
	return nil
}

// offerRestart offers a running VM the restart onto the image it holds staged, naming the urgent fix the image brings
// where it carries one: at once where the user passed restart, at a terminal once the user agrees, and otherwise by
// naming the command. It never restarts unasked, and leaves a stopped VM to its next start, which takes the image.
func offerRestart(cmd *cobra.Command, m machine, reason string, restart bool) error {
	out := cmd.OutOrStdout()
	fix := ""
	// Name the fix the image brings
	if reason != "" {
		fix = fmt.Sprintf("The VM's new image fixes %s. ", reason)
	}
	// Leave a stopped VM to its next start
	if !m.running(cmd.Context()) {
		fmt.Fprintf(out, "%sThe VM takes its new image at its next start\n", fix)
		return nil
	}
	// Name the command where nobody is there to ask
	if !restart && !isTerminal(cmd.InOrStdin()) {
		fmt.Fprintf(out, "%sRestart the VM onto its new image with %s\n", fix, homeCommand(m.r, "update image --restart"))
		return nil
	}
	// Ask at the terminal, where the user passed no restart
	if !restart {
		fmt.Fprintf(out, "%sA restart onto it stops the cage and the work that runs in it.\n", fix)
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
// A VM whose cage stays unknown keeps running.
func (m machine) restart(cmd *cobra.Command) error {
	caged, err := m.caged(cmd.Context())
	// Hand back a VM whose cage stays unknown, which keeps running
	if err != nil {
		return fmt.Errorf("see whether the cage runs in the VM %s, which keeps running: %w", m.name, err)
	}
	// Hand back a VM that keeps running
	if err := m.stop(cmd); err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Starting the VM %s\n", m.name)
	started := m.d.Start(cmd.Context(), m.name)
	// Hand back a VM that fails to come up on either image, in the driver's words
	if started != nil && (!errors.Is(started, vm.ErrRolledBack) || !m.running(cmd.Context())) {
		return m.failure("start the VM", started, "o3s init")
	}
	// Leave a cage that was stopped as it was
	if !caged {
		return started
	}
	// Hand back a host process that stays silent
	if err := hostUp(cmd, m.r); err != nil {
		return errors.Join(started, err)
	}
	// Hand back a cage that fails to come up
	if err := m.startCage(cmd, "--existing"); err != nil {
		return errors.Join(started, err)
	}
	return started
}

// caged reports whether the cage runs in the machine's VM, and hands back a VM that fails to say.
func (m machine) caged(ctx context.Context) (bool, error) {
	var out strings.Builder
	err := m.d.Exec(ctx, m.name, nil, &out, io.Discard, cages...)
	return strings.TrimSpace(out.String()) != "", err
}

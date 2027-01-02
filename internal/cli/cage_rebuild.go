package cli

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/rebuild"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// cageRebuild is the command that rebuilds a home's cage, which every message that leaves the rebuild to the user names.
const cageRebuild = "cage rebuild"

// rebuildCommand is the command line that rebuilds the cage of a home from any folder.
func rebuildCommand(r homes.Record) string {
	return homeCommand(r, cageRebuild)
}

// rebuildHere is the command line that rebuilds the cage of the home a command works on.
func rebuildHere() string {
	r, err := currentHome()
	// Name the plain command where the home stays unknown
	if err != nil {
		return "o3s " + cageRebuild
	}
	return rebuildCommand(r)
}

// newCageRebuild builds the command that rebuilds the home's cage from its files, where the home's stack runs.
func newCageRebuild() *cobra.Command {
	return &cobra.Command{
		Use:   "rebuild",
		Short: "Rebuild the home's cage from its files, in the home's VM where it lives in one",
		Args:  usage(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			r, err := cageHome()
			// Hand back a folder that lacks a home
			if err != nil {
				return err
			}
			return rebuildCage(cmd, r)
		},
	}
}

// rebuildCage rebuilds the cage of a home where its stack runs: through the o3s in the home's VM for a home in one, and
// with the devcontainer CLI on this machine otherwise.
func rebuildCage(cmd *cobra.Command, r homes.Record) error {
	// Rebuild the cage of a home in a VM inside that VM
	if r.Driven() {
		m, err := managed(r)
		// Hand back a VM out of reach
		if err != nil {
			return err
		}
		return m.rebuild(cmd)
	}
	// Bring the VM's engine onto the proxy's CA the system trusts before the rebuild pulls through the proxy
	if r.Guest {
		// Hand back an engine that keeps its CA
		if err := engineOnCA(cmd, r); err != nil {
			return err
		}
	}
	cli, ok := rebuild.CLI()
	// Point at the installer where the devcontainer CLI is missing
	if !ok {
		return fmt.Errorf("%s runs the devcontainer CLI, which install.sh installs unless run with --no-devcontainer", cmd.CommandPath())
	}
	return rebuild.Run(cmd.Context(), cli, r.Path, cmd.OutOrStdout())
}

// engineOnCA restarts the VM's engine where the trust bundle, which holds the proxy's CA, changed since the engine
// started, as the engine reads the bundle once as it starts. An engine that runs a job stays as it is, so the job runs to its end,
// and an image whose engine notes no CA leaves the engine as it runs, naming the restart that brings the CA.
func engineOnCA(cmd *cobra.Command, r homes.Record) error {
	// Leave the engine of an image that notes no CA as it runs, naming the restart
	if _, err := exec.LookPath(vm.EngineCA); err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "This VM's image notes no proxy CA for its engine. Where the rebuild's pulls turn the proxy's certificate down, restart the engine with sudo systemctl restart docker.service and run %s again.\n", rebuildCommand(r))
		return nil
	}
	err := exec.CommandContext(cmd.Context(), vm.EngineCA, "stale").Run()
	// Leave an engine whose CA stands, as a check that fails without an exit code reads
	if _, ok := errors.AsType[*exec.ExitError](err); ok {
		return nil
	}
	// Hand back a check that fails to run
	if err != nil {
		return fmt.Errorf("check the engine's trust bundle: %w", err)
	}
	out, err := exec.CommandContext(cmd.Context(), "docker", "ps", "-q", "--filter", "name=^o3s-job-").Output()
	// Hand back an engine that fails to list its jobs
	if err != nil {
		return fmt.Errorf("list the jobs on this VM's engine: %w", err)
	}
	// Leave an engine that runs a job, naming the rebuild to run once it ends
	if jobs := strings.Fields(string(out)); len(jobs) > 0 {
		return fmt.Errorf("a job runs on this VM's engine, which restarts to take the proxy's new CA: run %s once it ends (%s)", rebuildCommand(r), strings.Join(jobs, ", "))
	}
	// Restart the engine, which answers once it runs again
	if out, err := exec.CommandContext(cmd.Context(), "sudo", "-n", "systemctl", "restart", "docker.service").CombinedOutput(); err != nil {
		return fmt.Errorf("restart the engine onto the proxy's CA: %w\n%s", err, out)
	}
	return nil
}

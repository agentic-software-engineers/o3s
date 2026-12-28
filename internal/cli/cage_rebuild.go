package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/rebuild"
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

// rebuildable reports whether this machine reaches what the rebuild of a home's cage takes: the home's VM, or the
// devcontainer CLI for a home whose stack runs here.
func rebuildable(r homes.Record) bool {
	_, ok := rebuild.CLI()
	return r.Driven() || ok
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
	cli, ok := rebuild.CLI()
	// Point at the installer where the devcontainer CLI is missing
	if !ok {
		return fmt.Errorf("%s runs the devcontainer CLI, which install.sh installs unless run with --no-devcontainer", cmd.CommandPath())
	}
	return rebuild.Run(cmd.Context(), cli, r.Path, cmd.OutOrStdout())
}

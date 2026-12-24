package cli

import (
	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/job"
	"github.com/agentic-software-engineers/o3s/internal/paths"
)

// newHostJob builds the commands that run inside a home's VM and ready what a host job of the home runs on there.
func newHostJob() *cobra.Command {
	c := &cobra.Command{
		Use:   "job",
		Short: "Ready the image and the folders a host job runs on in this VM",
		Args:  usage(cobra.NoArgs),
	}
	c.AddCommand(newHostJobBuild(), newHostJobShare())
	return c
}

// newHostJobBuild builds the command that builds a host job's image on this VM's Docker from the files on stdin.
func newHostJobBuild() *cobra.Command {
	return &cobra.Command{
		Use:   "build <tag>",
		Short: "Build a host job's image under the tag from the image's files on stdin, as a tar archive",
		Args:  usage(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			img, err := job.ReadImage(cmd.InOrStdin(), args[0])
			// Hand back files that fail to arrive
			if err != nil {
				return err
			}
			return buildHere(cmd.Context(), img, cmd.OutOrStdout())
		},
	}
}

// newHostJobShare builds the command that lays a folder of the host out among this VM's job shares under its name.
func newHostJobShare() *cobra.Command {
	return &cobra.Command{
		Use:   "share <name>",
		Short: "Lay a folder of the host out among the job shares under the name, from a tar archive on stdin",
		Args:  usage(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			_, err := job.Receive(cmd.InOrStdin(), paths.GuestJobShares, args[0])
			return err
		},
	}
}

package cli

import (
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/menu"
)

// newJob builds the commands that show, add and remove the jobs the cage may ask the host to run.
func newJob() *cobra.Command {
	j := group("job", "Show, add or remove the jobs the cage may ask the host to run", showJobs)
	j.AddCommand(edits(newJobAdd()), edits(newJobRm()))
	return j
}

// newJobAdd builds the command that adds a job, or replaces it, from its policy as JSON on stdin.
func newJobAdd() *cobra.Command {
	return &cobra.Command{
		Use:   "add <name>",
		Short: "Add a job, or replace it, from its policy as JSON on stdin",
		Args:  usage(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			in := cmd.InOrStdin()
			// Turn away a policy typed at a terminal, which arrives as a file or from a pipe
			if isTerminal(in) {
				return fmt.Errorf("%w: pipe the policy on stdin, as in: o3s job add %s < policy.json", ErrUsage, name)
			}
			j, err := config.ReadJob(in)
			// Hand back a policy that fails to read
			if err != nil {
				return err
			}
			// Turn away a policy that names a job apart from the command's
			if j.Name != "" && j.Name != name {
				return fmt.Errorf("%w: the policy names the job %s, the command %s", ErrUsage, j.Name, name)
			}
			j.Name = name
			replaced := false
			err = edit(config.Load, func(c *config.Config) error {
				var err error
				replaced, err = c.SetJob(j)
				return err
			})
			// Hand back a policy the settings turn away
			if err != nil {
				return err
			}
			added := "Added"
			// Name a policy that replaced the one before it
			if replaced {
				added = "Replaced"
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s %s\n", added, name)
			return nil
		},
	}
}

// newJobRm builds the command that removes jobs, once the user agrees.
func newJobRm() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "rm <name>...",
		Short: "Remove jobs",
		Args:  usage(cobra.MinimumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := homeConfig()
			// Hand back a home that fails to load
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			// Name every job that leaves
			for _, name := range args {
				// Turn away a job the settings lack
				if _, ok := c.FindJob(name); !ok {
					return fmt.Errorf("%w %s", config.ErrUnknownJob, name)
				}
				say(out, "  - "+name)
			}
			ok, err := confirm(cmd.InOrStdin(), out, isTerminal(cmd.InOrStdin()), yes, "remove")
			// Hand back an answer that fails to arrive
			if err != nil {
				return err
			}
			// Leave the jobs as they were when the user declines
			if !ok {
				fmt.Fprintln(out, "Left the jobs as they were")
				return nil
			}
			err = edit(config.Load, func(c *config.Config) error {
				// Remove every job the command names
				for _, name := range args {
					// Hand back a job that left meanwhile
					if err := c.RemoveJob(name); err != nil {
						return err
					}
				}
				return nil
			})
			// Hand back settings that fail to change
			if err != nil {
				return err
			}
			// Name every job that left
			for _, name := range args {
				fmt.Fprintf(out, "Removed %s\n", name)
			}
			return nil
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "remove without asking")
	return cmd
}

// showJobs writes every job with its ref, its features, the hosts it reaches and what it hands back.
func showJobs(cmd *cobra.Command) error {
	c, err := homeConfig()
	// Hand back a home that fails to load
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, strings.Join(menu.JobHeader, "\t"))
	// Write a row per job
	for _, j := range c.Jobs {
		fmt.Fprintln(w, strings.Join(append([]string{j.Name}, menu.Plain(menu.JobRow(j))...), "\t"))
	}
	return w.Flush()
}

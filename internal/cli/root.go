package cli

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/release"
	"github.com/agentic-software-engineers/o3s/internal/report"
)

// newRoot builds the o3s command tree, wired to the given streams.
func newRoot(s Streams) *cobra.Command {
	root := &cobra.Command{
		Use:           "o3s",
		Short:         "Set up the cage an o3s home runs",
		Version:       release.Running(),
		Args:          usage(cobra.NoArgs),
		SilenceErrors: true,
		SilenceUsage:  true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			current(cmd, "")
			return cmd.Help()
		},
	}
	root.SetIn(s.In)
	root.SetOut(s.Out)
	root.SetErr(s.Err)
	homeName = ""
	root.PersistentFlags().StringVar(&homeName, "home", "", "the home to work on, by its name, in place of the one the working folder or the default names")
	addEventsFlag(root)
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return fmt.Errorf("%w: %w", ErrUsage, err)
	})
	// Hand the command's reporter on, turn away a change to the files of a home whose host owns them, and tell the host
	// process of the shell's agent
	root.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		// Hand the command's reporter to the layers it calls, so they report their own steps
		if !reportsNothing(cmd) {
			cmd.SetContext(report.WithReporter(cmd.Context(), reporter(cmd)))
		}
		// Hand back a change the host owns
		if err := ownedByHost(cmd); err != nil {
			return err
		}
		reportAgent(cmd.Context())
		return nil
	}
	root.AddCommand(newInit(), newList(), newHome(), newApproval(), newFirewall(), newJob(), newKey(), newSecret(), newFeature(),
		newProject(), newCage(), edits(newUpdate()), newAutostart(), newHost(), streams(newSSHProxy()), streams(newVZRun()))
	return root
}

// carriesStreams marks a command whose output carries a stream or a protocol of its own, such as a connection or the
// output of a command in the cage, which names no outcome of its own.
const carriesStreams = "o3s.carries-streams"

// streams marks a command, and every command under it, as one whose output carries a stream of its own.
func streams(c *cobra.Command) *cobra.Command {
	// Mark the command itself
	if c.Annotations == nil {
		c.Annotations = map[string]string{}
	}
	c.Annotations[carriesStreams] = "true"
	// Mark every command under it
	for _, sub := range c.Commands() {
		streams(sub)
	}
	return c
}

// changesHome marks a command that changes a home's files, which the host owns for a home in its VM.
const changesHome = "o3s.changes-home"

// edits marks a command as one that changes a home's files.
func edits(c *cobra.Command) *cobra.Command {
	c.Annotations = map[string]string{changesHome: "true"}
	return c
}

// errHostOwned marks a change to the files of a home inside its VM, which go through the host that owns them.
var errHostOwned = errors.New("the host owns this home's files")

// ownedByHost turns away a command that changes the files of a home its host pushed into this VM, naming the command
// that makes the change on the host, which pushes it into the VM.
func ownedByHost(cmd *cobra.Command) error {
	// Leave a command that leaves the home's files as they are to itself
	if cmd.Annotations[changesHome] != "true" {
		return nil
	}
	r, err := currentHome()
	// Leave a home on this machine, or one that stays unknown, to the command itself
	if err != nil || !r.Guest {
		return nil
	}
	return fmt.Errorf("%w, run %s on the host", errHostOwned, homeCommand(r, strings.TrimPrefix(cmd.CommandPath(), cmd.Root().Name()+" ")))
}

// usage marks every rejected argument list as a usage error.
func usage(args cobra.PositionalArgs) cobra.PositionalArgs {
	return func(cmd *cobra.Command, a []string) error {
		// Mark the rejection as a usage error
		if err := args(cmd, a); err != nil {
			return fmt.Errorf("%w: %w", ErrUsage, err)
		}
		return nil
	}
}

// group builds a command whose own name shows what it holds: its view at a terminal, and plain tables
// where its output goes on to a pipe, a file or a flag asks for another form.
func group(use, short string, show func(cmd *cobra.Command) error) *cobra.Command {
	return &cobra.Command{
		Use:   use,
		Short: short,
		Args:  usage(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			// Open the group's view for a user at a terminal whose call sets zero flags of its own
			show := show
			if cmd.LocalNonPersistentFlags().NFlag() == 0 && isInteractive(cmd.InOrStdin(), cmd.OutOrStdout()) {
				show = func(cmd *cobra.Command) error {
					return openMenu(cmd.Context(), nil, strings.Fields(cmd.CommandPath())[1:])
				}
			}
			return shown(cmd, show(cmd))
		},
	}
}

// homeName is the home --home names, and empty where the command leaves the choice to the working folder.
var homeName string

// errSeveralHomes marks a machine that keeps several homes, none of which the flag or the working folder names.
var errSeveralHomes = errors.New("this machine keeps several homes")

// errNoHomeYet marks a machine that keeps no home a command could work on.
var errNoHomeYet = fmt.Errorf("%w yet, make one with o3s init", config.ErrNoHome)

// currentHome finds the home a command works on: the one --home names, else the home whose folder holds the working
// folder, else the only home this machine keeps. Among several it names them, for the user to pick one.
func currentHome() (homes.Record, error) {
	// Take the home --home names
	if homeName != "" {
		return homes.Load(homeName)
	}
	dir, err := os.Getwd()
	// Take the home whose folder holds the working folder
	if r, ok := homes.Holding(dir); err == nil && ok {
		return r, nil
	}
	all := homes.List()
	// Take the only home, point a machine without one at init, and ask for the name among several
	switch len(all) {
	case 0:
		return homes.Record{}, errNoHomeYet
	case 1:
		return all[0], nil
	}
	names := make([]string, len(all))
	// Name every home this machine keeps
	for i, r := range all {
		names[i] = r.Name
	}
	return homes.Record{}, fmt.Errorf("%w: %s, name one with --home", errSeveralHomes, strings.Join(names, ", "))
}

// workingHome finds the folder of the home a command works on, for a command that reads the home's files on this
// machine.
func workingHome() (string, error) {
	r, err := currentHome()
	return r.Path, err
}

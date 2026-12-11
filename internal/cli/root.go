package cli

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/homes"
)

// newRoot builds the o3s command tree, wired to the given streams.
func newRoot(s Streams) *cobra.Command {
	root := &cobra.Command{
		Use:           "o3s",
		Short:         "Set up the cage an o3s home runs",
		Version:       version(),
		Args:          usage(cobra.NoArgs),
		SilenceErrors: true,
		SilenceUsage:  true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	root.SetIn(s.In)
	root.SetOut(s.Out)
	root.SetErr(s.Err)
	homeName = ""
	root.PersistentFlags().StringVar(&homeName, "home", "", "the home to work on, by its name, in place of the one the working folder or the default names")
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return fmt.Errorf("%w: %w", ErrUsage, err)
	})
	root.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		// Turn away a change to the files of a home whose host owns them
		if err := ownedByHost(cmd); err != nil {
			return err
		}
		return intoItsVM(cmd)
	}
	root.AddCommand(newInit(), newHome(), onHomeFiles(newFirewall()), onHomeFiles(newSecret()), onHomeFiles(newFeature()),
		onHomeFiles(newProject()), newCage(), edits(newUpdate()), onHomeFiles(newHost()), newSSHProxy(), newVZRun())
	return root
}

// homeFiles marks a command that works on a home's files, which a home in its VM keeps there.
const homeFiles = "o3s.home-files"

// onHomeFiles marks a command, with every command below it, as one that works on a home's files.
func onHomeFiles(c *cobra.Command) *cobra.Command {
	c.Annotations = map[string]string{homeFiles: "true"}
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

// invocation is the command line o3s runs, with the choice of home taken out, as a home's VM runs it in turn.
var invocation []string

// intoItsVM runs a command that works on a home's files in the home's VM, where those files live, through the o3s the
// VM runs. That o3s works on the home the VM holds, so the choice of home stays out of the command line it gets.
func intoItsVM(cmd *cobra.Command) error {
	// Leave a command that works elsewhere than on a home's files to itself
	if !worksOnHomeFiles(cmd) {
		return nil
	}
	r, err := currentHome()
	// Leave a home on this machine, or one that stays unknown, to the command itself
	if err != nil || !r.InVM() {
		return nil
	}
	m, err := managed(r)
	// Hand back a VM out of reach
	if err != nil {
		return err
	}
	// Hand back the failure of the command in the VM, or a VM that stays down
	if err := m.shell(cmd, append([]string{"o3s"}, invocation...)); err != nil {
		return err
	}
	return errExit{code: 0}
}

// worksOnHomeFiles reports whether a command, or one above it, works on a home's files.
func worksOnHomeFiles(cmd *cobra.Command) bool {
	// Look at the command and every one above it
	for c := cmd; c != nil; c = c.Parent() {
		// Take a command marked as one on a home's files
		if c.Annotations[homeFiles] == "true" {
			return true
		}
	}
	return false
}

// withoutHome hands back the command line with the choice of home taken out.
func withoutHome(args []string) []string {
	var out []string
	// Copy every word apart from --home and its value
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--home":
			i++
		case strings.HasPrefix(args[i], "--home="):
		default:
			out = append(out, args[i])
		}
	}
	return out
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
			if cmd.LocalNonPersistentFlags().NFlag() == 0 && isInteractive(cmd.InOrStdin(), cmd.OutOrStdout()) {
				return openMenu(cmd.Context(), nil, strings.Fields(cmd.CommandPath())[1:])
			}
			return show(cmd)
		},
	}
}

// homeName is the home --home names, and empty where the command leaves the choice to the working folder.
var homeName string

// errNoHomeYet marks a machine that keeps no home a command could work on.
var errNoHomeYet = fmt.Errorf("%w yet, make one with o3s init", config.ErrNoHome)

// currentHome finds the home a command works on: the one --home names, else the home whose folder holds the working
// folder, else the default home.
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
	r, err := homes.Load(homes.Default)
	// Point a machine that keeps no home at the command that makes one
	if errors.Is(err, homes.ErrUnknown) {
		return homes.Record{}, errNoHomeYet
	}
	return r, err
}

// workingHome finds the folder of the home a command works on, for a command that reads the home's files on this
// machine. A home in its VM keeps its files there, which reads as a home this machine lacks.
func workingHome() (string, error) {
	r, err := currentHome()
	// Hand back a home that stays unknown
	if err != nil {
		return "", err
	}
	// Read a home in its VM as one whose files this machine lacks
	if r.InVM() {
		return "", fmt.Errorf("%w on this machine, the home %s lives in its VM", config.ErrNoHome, r.Name)
	}
	return r.Path, nil
}

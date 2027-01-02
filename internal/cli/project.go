package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/blocked"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/project"
	"github.com/agentic-software-engineers/o3s/internal/workspace"
)

// newProject builds the commands that show, clone, create and remove the projects in the home's workspace.
func newProject() *cobra.Command {
	p := group("project", "Show, clone, create or remove the projects in the workspace", showProjects)
	p.AddCommand(edits(newProjectAdd()), edits(newProjectCreate()), edits(newProjectRm()))
	return p
}

// newProjectAdd builds the command that clones repositories into the projects volume and lists them in the workspace.
func newProjectAdd() *cobra.Command {
	return &cobra.Command{
		Use:   "add <repository>...",
		Short: "Clone repositories into ~/projects/<host>/<owner>/<name> and add them to the workspace",
		Args:  usage(cobra.MinimumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			repos, err := parseRepos(args)
			// Hand back a repository o3s fails to read
			if err != nil {
				return err
			}
			r, err := cageHome()
			// Hand back a folder that lacks a home
			if err != nil {
				return err
			}
			dir := r.Path
			c, err := config.Load(dir)
			// Hand back a home whose settings fail to load
			if err != nil {
				return err
			}
			ws, err := workspace.Load(home.Workspace(dir))
			// Hand back a workspace that fails to load
			if err != nil {
				return err
			}
			// Check every repository before the cage comes up
			for _, repo := range repos {
				// Turn away a clone the allowlist would block, with the command that opens the way
				if !c.Allows(config.Run, repo.Host, repo.Port) {
					return fmt.Errorf("the firewall blocks %s:%d, allow it with: o3s firewall add %s --port %s", repo.Host, repo.Port, repo.Host,
						config.JoinPorts(c.PortsWith(repo.Host, repo.Port)))
				}
				// Turn away a project whose folder the workspace lists already
				if listed(ws, repo.Path()) {
					return fmt.Errorf("%s is %w", repo.Path(), workspace.ErrListed)
				}
			}
			cg, err := cageOf(cmd, r)
			// Hand back a cage out of reach
			if err != nil {
				return err
			}
			// Clone every repository in turn
			for _, repo := range repos {
				// Hand back a clone that fails, the ones before it kept
				if err := cloneInto(cmd, cg, dir, ws, repo, agentless(r), firewallRefused(cmd, r)); err != nil {
					return err
				}
			}
			return nil
		},
	}
}

// agentUnreachable is how ssh-add exits where it reaches no agent, apart from an agent that holds no key.
const agentUnreachable = 2

// cloneInto clones a repository in the cage and lists it in the workspace where the cage reads it, and turns away a
// clone over SSH whose cage reaches no agent, naming the host process that relays it, or whose agent holds no key,
// naming the way to bind one and the agent the shell lacks where it is agentless, each with the way to add the project
// again.
func cloneInto(
	cmd *cobra.Command, cg inCage, dir string, ws *workspace.Workspace, repo project.Repository, agentless bool,
	refused func(time.Time) []blocked.Name,
) error {
	// Look for a key in the cage's SSH agent, which a clone over SSH signs with
	if repo.SSH {
		_, code, err := cg.run(cmd, "ssh-add", "-l")
		// Hand back an agent check that fails to run, and name what a clone over SSH waits for
		switch {
		case err != nil:
			return err
		case code == agentUnreachable:
			return fmt.Errorf("the cage reaches no SSH agent to clone %s, as the host process that relays it is down, "+
				"start it and add the project again:\n  o3s host start\n  o3s project add %s", repo.FullName(), repo.Short())
		case code != 0 && agentless:
			return fmt.Errorf("no SSH agent in this shell to clone %s, start one or connect with ssh -A, bind a key "+
				"and add the project again:\n  o3s key add <name> --host %s\n  o3s project add %s", repo.FullName(),
				repo.Host, repo.Short())
		case code != 0:
			return fmt.Errorf("no key in the cage's SSH agent to clone %s, bind one and add the project again:\n"+
				"  o3s key add <name> --host %s\n  o3s project add %s", repo.FullName(), repo.Host, repo.Short())
		}
	}
	since := time.Now()
	// git tells its reasons in the C locale, the lines turnedDown reads, whatever language the home's features set
	_, told, code, err := cg.told(cmd, "env", "LC_ALL=C", "git", "clone", repo.URL, repo.Path())
	// Hand back a clone that fails to run
	if err != nil {
		return err
	}
	// Hand back a clone git turned down, its reason on stderr already, with the step that lets it through
	if code != 0 {
		return turnedDown(repo, told, code, func() []blocked.Name { return refused(since) })
	}
	// Hand back a workspace that stays unwritten
	if err := addFolder(cmd.Context(), cg, dir, ws, repo); err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Added %s\n", repo.FullName())
	return nil
}

// agentless reports whether the shell hands the home's host process no agent, where the home's host takes the agents
// of the user's shells.
func agentless(r homes.Record) bool {
	return !r.Guest && shellAgent(r) == (hostd.Agent{})
}

// The lines git and SSH tell a clone's failure by, which stay the same across their releases and the forges.
var (
	// keyTurnedAway is how SSH tells of a forge that accepts none of the keys offered.
	keyTurnedAway = "Permission denied (publickey"
	// noRepository is how the forges and git tell of a repository the clone finds none of.
	noRepository = []string{"Repository not found", "does not appear to be a git repository"}
	// outOfReach is how SSH and git tell of a host that gave no answer.
	outOfReach = []string{"Could not resolve host", "Connection timed out", "Connection refused", "Failed to connect to"}
)

// turnedDown names why a clone failed and the step that lets it through with the add to run again: the hosts to allow
// that the firewall refused during the clone, as refused tells, the way a forge's redirect reaches them past the host
// the allowlist let through, and else by git's own words the key to add at a forge that turns it away, the name and the
// access to check for a repository the forge finds none of, or the host out of reach.
func turnedDown(repo project.Repository, told string, code int, refused func() []blocked.Name) error {
	again := "  o3s project add " + repo.Short()
	hosts := refused()
	// Name the step by the firewall's record first, and by the reason git told after
	switch {
	case len(hosts) > 0:
		return fmt.Errorf("the clone of %s reached hosts the firewall turned away, allow them and add the project again:\n"+
			"%s%s", repo.FullName(), allowing(hosts, repo.Port), again)
	case strings.Contains(told, keyTurnedAway):
		return fmt.Errorf("%s turns the key away to clone %s, add its public key to your account there and add the project "+
			"again:\n  ssh-add -L\n%s", repo.Host, repo.FullName(), again)
	case containsAny(told, noRepository):
		return fmt.Errorf("%s has no repository %s the key reads, check its name and your access there and add the project "+
			"again:\n%s", repo.Host, repo.FullName(), again)
	case containsAny(told, outOfReach):
		return fmt.Errorf("%s stayed out of reach for the clone of %s, add the project again once it answers:\n%s",
			repo.Host, repo.FullName(), again)
	}
	return fmt.Errorf("git clone %s exited with %d", repo.URL, code)
}

// allowing lists the rule that allows each refused host on the clone's port, a redirect keeping its scheme, in the
// order of their names.
func allowing(hosts []blocked.Name, port int) string {
	names := make([]string, 0, len(hosts))
	// Take each refused host by its name
	for _, h := range hosts {
		names = append(names, h.Name)
	}
	slices.Sort(names)
	var rules strings.Builder
	// Write the rule for each host, one line each
	for _, name := range names {
		fmt.Fprintf(&rules, "  o3s firewall add %s --port %d\n", name, port)
	}
	return rules.String()
}

// containsAny reports whether the text holds any of the lines.
func containsAny(text string, lines []string) bool {
	return slices.ContainsFunc(lines, func(l string) bool { return strings.Contains(text, l) })
}

// firewallRefused asks the home's host process for the names its firewall refused since a time, none where the process
// stays silent.
func firewallRefused(cmd *cobra.Command, r homes.Record) func(time.Time) []blocked.Name {
	return func(since time.Time) []blocked.Name {
		names, _ := hostd.Refused(cmd.Context(), hostd.Locate(r.Name, r.Path).Control(), since)
		return names
	}
}

// parseRepos reads every repository a command line names.
func parseRepos(args []string) ([]project.Repository, error) {
	repos := make([]project.Repository, 0, len(args))
	// Read every repository in the order given
	for _, arg := range args {
		repo, err := project.Parse(arg)
		// Hand back a repository o3s fails to read
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrUsage, err)
		}
		repos = append(repos, repo)
	}
	return repos, nil
}

// newProjectCreate builds the command that starts an empty repository in the projects volume and lists it in the workspace.
func newProjectCreate() *cobra.Command {
	return &cobra.Command{
		Use:   "create <repository>",
		Short: "Start an empty repository in ~/projects/<host>/<owner>/<name> and add it to the workspace",
		Args:  usage(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, err := project.Parse(args[0])
			// Hand back a repository o3s fails to read
			if err != nil {
				return fmt.Errorf("%w: %w", ErrUsage, err)
			}
			r, err := cageHome()
			// Hand back a folder that lacks a home
			if err != nil {
				return err
			}
			dir := r.Path
			ws, err := workspace.Load(home.Workspace(dir))
			// Hand back a workspace that fails to load
			if err != nil {
				return err
			}
			path := repo.Path()
			// Turn away a project whose folder the workspace lists already
			if listed(ws, path) {
				return fmt.Errorf("%s is %w", path, workspace.ErrListed)
			}
			cg, err := cageOf(cmd, r)
			// Hand back a cage out of reach
			if err != nil {
				return err
			}
			held, _, err := cg.run(cmd, "ls", "-A", path)
			// Hand back a look into the folder that fails to run
			if err != nil {
				return err
			}
			// Turn away a folder that holds files, so everything there stays intact
			if strings.TrimSpace(held) != "" {
				return fmt.Errorf("%s holds files already, add it with o3s project add or pick another name", path)
			}
			_, code, err := cg.run(cmd, "git", "init", "--quiet", path)
			// Hand back a repository that fails to start
			if err != nil {
				return err
			}
			// Hand back a repository git turned down, its reason on stderr already
			if code != 0 {
				return fmt.Errorf("git init %s exited with %d", path, code)
			}
			// Hand back a workspace that stays unwritten
			if err := addFolder(cmd.Context(), cg, dir, ws, repo); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Created %s\n", repo.FullName())
			return nil
		},
	}
}

// newProjectRm builds the command that deletes projects' folders and takes them off the workspace, once the user
// types each name.
func newProjectRm() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "rm <repository>...",
		Short: "Delete projects' folders and remove them from the workspace, once you type each owner/name",
		Args:  usage(cobra.MinimumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			repos, err := parseRepos(args)
			// Hand back a repository o3s fails to read
			if err != nil {
				return err
			}
			r, err := cageHome()
			// Hand back a folder that lacks a home
			if err != nil {
				return err
			}
			dir := r.Path
			ws, err := workspace.Load(home.Workspace(dir))
			// Hand back a workspace that fails to load
			if err != nil {
				return err
			}
			// Turn away a project the workspace lacks, before anything is deleted
			for _, repo := range repos {
				// Name the project the workspace lacks
				if !listed(ws, repo.Path()) {
					return fmt.Errorf("unknown project %s, o3s project lists them", repo.FullName())
				}
			}
			// Turn away a run that lacks a terminal to type the names at
			if !yes && !isTerminal(cmd.InOrStdin()) {
				return fmt.Errorf("%w: pass --yes to delete without a terminal", ErrUsage)
			}
			cg, err := cageOf(cmd, r)
			// Hand back a cage out of reach
			if err != nil {
				return err
			}
			// Delete every project once its name is typed
			for _, repo := range repos {
				// Ask for owner/name before anything is deleted
				if !yes {
					// Hand back a deletion the user left unconfirmed
					if err := confirmName(cmd, repo.FullName()); err != nil {
						return err
					}
				}
				_, code, err := cg.run(cmd, "rm", "-rf", repo.Path())
				// Hand back a deletion that fails to run
				if err != nil {
					return err
				}
				// Hand back a folder that stays, its reason on stderr already
				if code != 0 {
					return fmt.Errorf("rm %s exited with %d", repo.Path(), code)
				}
				ws.Remove(repo.Path())
				// Hand back a workspace that stays unwritten
				if err := saveWorkspace(cmd.Context(), cg, dir, ws); err != nil {
					return err
				}
				fmt.Fprintf(cmd.OutOrStdout(), "Removed %s\n", repo.FullName())
			}
			return nil
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "delete without typing the names")
	return cmd
}

// showProjects writes the projects the workspace lists.
func showProjects(cmd *cobra.Command) error {
	r, err := cageHome()
	// Hand back a folder that lacks a home
	if err != nil {
		return err
	}
	dir := r.Path
	ws, err := workspace.Load(home.Workspace(dir))
	// Hand back a workspace that fails to load
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tPATH")
	// Write a row per project, in the order the workspace holds them
	for _, r := range projects(ws) {
		fmt.Fprintf(w, "%s\t%s\n", r.FullName(), r.Path())
	}
	return w.Flush()
}

// projects lists the repositories the workspace's folders hold in the projects volume.
func projects(ws *workspace.Workspace) []project.Repository {
	var out []project.Repository
	// Take every folder that holds a project
	for _, f := range ws.Folders() {
		// Take a folder laid out as host/owner/name in the volume
		if r, ok := project.At(f.Path); ok {
			out = append(out, r)
		}
	}
	return out
}

// listed reports whether the workspace lists a folder.
func listed(ws *workspace.Workspace, path string) bool {
	return slices.ContainsFunc(ws.Folders(), func(f workspace.Folder) bool { return f.Path == path })
}

// addFolder lists a project's folder in the workspace under its owner/name and saves it where the cage reads it.
func addFolder(ctx context.Context, cg inCage, dir string, ws *workspace.Workspace, repo project.Repository) error {
	// Hand back a folder the workspace turns away
	if err := ws.Add(workspace.Folder{Name: repo.FullName(), Path: repo.Path()}); err != nil {
		return err
	}
	return saveWorkspace(ctx, cg, dir, ws)
}

// saveWorkspace saves the workspace in the home's files and hands them to where the cage runs.
func saveWorkspace(ctx context.Context, cg inCage, dir string, ws *workspace.Workspace) error {
	// Hand back a workspace that stays unwritten
	if err := ws.Save(home.Workspace(dir)); err != nil {
		return err
	}
	return cg.land(ctx)
}

// errNotConfirmed marks a deletion the user declined to confirm.
var errNotConfirmed = errors.New("the name does not match, nothing deleted")

// confirmName asks the user to type a name before a deletion, so every deletion is deliberate.
func confirmName(cmd *cobra.Command, want string) error {
	fmt.Fprintf(cmd.OutOrStdout(), "Type %q to confirm deletion: ", want)
	line, err := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
	// Read a failed read of an empty line as a refusal
	if err != nil && line == "" {
		return errNotConfirmed
	}
	// Turn away a name that differs
	if strings.TrimSpace(line) != want {
		return errNotConfirmed
	}
	return nil
}

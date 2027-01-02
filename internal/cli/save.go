package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/agekey"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/portable"
	"github.com/agentic-software-engineers/o3s/internal/sops"
	"github.com/agentic-software-engineers/o3s/internal/workspace"
)

// errInsideHome marks a folder to save in that lies in a home, whose own files it would overwrite or show the cage.
var errInsideHome = errors.New("lies in the home")

// newSave builds the command that keeps what a home is made from in a folder.
func newSave() *cobra.Command {
	var renew bool
	c := &cobra.Command{
		Use:   "save <folder>",
		Short: "Save the home's settings, features, project list and encrypted secrets in a folder, such as a private git repository",
		Args:  usage(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := apart(args[0])
			// Hand back a folder inside a home
			if err != nil {
				return err
			}
			r, err := cageHome()
			// Hand back a folder that lacks a home
			if err != nil {
				return err
			}
			h, err := portable.Read(r.Path)
			// Hand back a home that fails to read
			if err != nil {
				return err
			}
			sec, missing, err := homeSecrets(r)
			// Hand back secrets that fail to read
			if err != nil {
				return err
			}
			// Hand back a record of the secrets' rights that fails to read
			if err := h.TakeRights(hostd.Locate(r.Name, r.Path).Rights(), sec); err != nil {
				return err
			}
			key, err := saveKey(cmd, r, sec, renew)
			// Hand back a key that fails to read or come about, or one no terminal would show
			if err != nil {
				return err
			}
			left, err := addProjects(cmd, r, &h)
			// Hand back projects that stay unread
			if err != nil {
				return err
			}
			// Hand back a folder that fails to appear
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return err
			}
			// Hand back secrets that stay unwritten, before anything else of the home lands
			if err := sec.Write(cmd.Context(), sops.Ensured{}, dir, key.Recipient); err != nil {
				return err
			}
			// Hand back a home that stays unwritten
			if err := h.Write(dir); err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "Saved the home %s in %s\n", r.Name, dir)
			fmt.Fprintln(out, "Left on this machine: the sign-ins and the features' data")
			// Name the secrets another machine has to be given
			if len(missing.Secrets) > 0 {
				fmt.Fprintf(out, "Left out, without a value on this machine: %s\n", strings.Join(missing.Secrets, ", "))
			}
			// Name the age keys another machine has to be given
			if len(missing.Keys) > 0 {
				fmt.Fprintf(out, "Left out, age keys this machine lacks: %s\n", strings.Join(missing.Keys, ", "))
			}
			// Name the variables the folder shows, before the user hands it on
			if names := h.EnvNames(); len(names) > 0 {
				fmt.Fprintf(out, "Saved in plain text: %s. Store a value that is a secret with o3s secret add\n", strings.Join(names, ", "))
			}
			// Name the projects another machine lacks a part of
			for _, line := range left {
				fmt.Fprintln(out, line)
			}
			// Leave a key made before with its keeper
			if key.Identity == "" {
				return nil
			}
			// Show the private half before the public one is kept, so a save that fails here leaves the next one to make a
			// key the user sees
			if _, err := fmt.Fprintf(out, "The key that opens the secrets, shown this once. Keep it in your password manager:\n%s\n", key.Identity); err != nil {
				return err
			}
			return key.Keep(r.Name)
		},
	}
	c.Flags().BoolVar(&renew, "new-key", false, "encrypt the secrets to a new key, in place of one you lost")
	return c
}

// homeSecrets reads the secrets and the age keys the home's settings name, and names those this machine lacks.
func homeSecrets(r homes.Record) (portable.Secrets, portable.Missing, error) {
	c, err := config.Load(r.Path)
	// Hand back settings that fail to load
	if err != nil {
		return portable.Secrets{}, portable.Missing{}, err
	}
	_, store, err := loadSecrets()
	// Hand back a secrets file that fails to load
	if err != nil {
		return portable.Secrets{}, portable.Missing{}, err
	}
	return portable.ReadSecrets(c, store, agekey.Dir(r.Name))
}

// saveKey hands back the key to save the secrets to: the one an earlier save made, a new one where there is none or the
// user asks for it, and none for a home that keeps nothing secret. A new key shows at a terminal alone, which keeps it
// out of a script's log.
func saveKey(cmd *cobra.Command, r homes.Record, sec portable.Secrets, renew bool) (portable.Key, error) {
	// Leave a home without secrets without a key
	if sec.Empty() {
		return portable.Key{}, nil
	}
	// Take the key an earlier save made
	if !renew {
		k, ok, err := portable.LoadKey(r.Name)
		// Hand back that key, or a file that fails to read
		if ok || err != nil {
			return k, err
		}
	}
	// Turn away a save whose output no terminal shows
	if !isTerminal(cmd.OutOrStdout()) {
		return portable.Key{}, fmt.Errorf("%w: this save makes the key that opens the secrets and shows it once, so run it at a terminal: %s", ErrUsage, homeCommand(r, "save <folder>"))
	}
	return portable.NewKey()
}

// apart reads the folder to save in, and turns away one that lies in a home.
func apart(folder string) (string, error) {
	dir, err := filepath.Abs(folder)
	// Hand back a folder whose place stays unknown
	if err != nil {
		return "", err
	}
	// Look at the folder, and at the one above it where the folder is yet to exist
	for _, d := range []string{dir, filepath.Dir(dir)} {
		// Turn away a folder a home holds
		if r, ok := homes.Holding(d); ok {
			return "", fmt.Errorf("%w: %s %w %s, name a folder apart from it", ErrUsage, dir, errInsideHome, r.Name)
		}
	}
	return dir, nil
}

// addProjects adds the workspace's projects to the home with the remotes the cage's clones name, and hands back a line
// for each project that leaves something on this machine.
func addProjects(cmd *cobra.Command, r homes.Record, h *portable.Home) ([]string, error) {
	ws, err := workspace.Load(home.Workspace(r.Path))
	// Hand back a workspace that fails to load
	if err != nil {
		return nil, err
	}
	repos := projects(ws)
	// Leave the cage alone for a home without projects
	if len(repos) == 0 {
		return nil, nil
	}
	cg, err := cageOf(cmd, r)
	// Hand back a cage out of reach
	if err != nil {
		return nil, err
	}
	var ahead, local []string
	// Look at every project's clone
	for _, repo := range repos {
		printed, code, err := cg.run(cmd, portable.Look(repo.Path())...)
		// Hand back a look that fails to run
		if err != nil {
			return nil, err
		}
		// Hand back a look the cage turned down, its reason on stderr already
		if code != 0 {
			return nil, fmt.Errorf("looking at %s exited with %d", repo.Path(), code)
		}
		s, err := portable.ReadState(printed)
		// Hand back an answer that fails to read
		if err != nil {
			return nil, fmt.Errorf("%s: %w", repo.Path(), err)
		}
		// Keep a project another machine can clone, and note one that stays here
		switch {
		case s.Remote == "":
			local = append(local, repo.FullName())
			continue
		case s.Ahead:
			ahead = append(ahead, repo.FullName())
		}
		h.Projects = append(h.Projects, portable.Project{Name: repo.Short(), Remote: s.Remote})
	}
	var left []string
	// Name the projects to push
	if len(ahead) > 0 {
		left = append(left, "Work to push from this machine: "+strings.Join(ahead, ", "))
	}
	// Name the projects without a place to clone from
	if len(local) > 0 {
		left = append(left, "Left out, without a remote to clone from: "+strings.Join(local, ", "))
	}
	return left, nil
}

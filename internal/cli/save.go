package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/portable"
	"github.com/agentic-software-engineers/o3s/internal/workspace"
)

// errInsideHome marks a folder to save in that lies in a home, whose own files it would overwrite or show the cage.
var errInsideHome = errors.New("lies in the home")

// newSave builds the command that keeps what a home is made from in a folder.
func newSave() *cobra.Command {
	return &cobra.Command{
		Use:   "save <folder>",
		Short: "Save the home's settings, features and project list in a folder, such as a private git repository",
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
			left, err := addProjects(cmd, r, &h)
			// Hand back projects that stay unread
			if err != nil {
				return err
			}
			// Hand back a folder that fails to appear
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return err
			}
			// Hand back a home that stays unwritten
			if err := h.Write(dir); err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "Saved the home %s in %s\n", r.Name, dir)
			fmt.Fprintln(out, "Left on this machine: the secrets' values, the sign-ins and the features' data")
			// Name the variables the folder shows, before the user hands it on
			if names := h.EnvNames(); len(names) > 0 {
				fmt.Fprintf(out, "Saved in plain text: %s. Store a value that is a secret with o3s secret add\n", strings.Join(names, ", "))
			}
			// Name the projects another machine lacks a part of
			for _, line := range left {
				fmt.Fprintln(out, line)
			}
			return nil
		},
	}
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

package cli

import (
	"fmt"
	"io"
	"path"
	"slices"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/registry"
	"github.com/agentic-software-engineers/o3s/internal/update"
)

// newUpdate builds the command that brings the binary, the home's stack and its features up to date, all of them or
// the ones named.
func newUpdate() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "update [cli|stack|<feature>...]",
		Short: "Bring the cli, the home's stack and its features up to date, all of them or the ones named",
		Args:  usage(cobra.ArbitraryArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			t := readTargets(args)
			out := cmd.OutOrStdout()
			// Bring the binary up first where the update takes it in
			if t.binary {
				done, err := selfUpdate(cmd.Context(), cmd.InOrStdin(), out, cmd.ErrOrStderr(), yes, t.rest())
				// Leave the home to the new binary, which carries the update on
				if err != nil || done {
					return err
				}
			}
			// End an update that takes in the binary alone
			if !t.stack && len(t.features) == 0 && !t.all {
				return nil
			}
			dir, err := workingHome()
			// Hand back a working folder that stays unknown
			if err != nil {
				return err
			}
			plan, err := update.Check(cmd.Context(), dir)
			// Hand back a home that fails to compare
			if err != nil {
				return err
			}
			plan, err = t.narrow(plan)
			// Hand back a name the update finds current or missing
			if err != nil {
				return err
			}
			show(out, cmd.ErrOrStderr(), plan)
			// Leave a home that already holds what the binary and its stores ship
			if plan.Empty() {
				fmt.Fprintln(out, "Up to date")
				return nil
			}
			ok, err := confirm(cmd.InOrStdin(), out, isTerminal(cmd.InOrStdin()), yes, "update")
			// Hand back an answer that fails to arrive
			if err != nil {
				return err
			}
			// Leave the home as it was when the user declines
			if !ok {
				fmt.Fprintln(out, "Left the home as it was")
				return nil
			}
			hosts, err := plan.Apply(dir)
			// Hand back an update that fails to write
			if err != nil {
				return err
			}
			// Restart the stack where the allowlist changed
			if hosts {
				// Hand back a stack that fails to restart
				if err := restartStack(cmd); err != nil {
					return err
				}
			}
			r, err := currentHome()
			// Hand back a home that stays unknown
			if err != nil {
				return err
			}
			// Leave the rebuild to the user where this machine lacks what the rebuild takes
			if !rebuildable(r) {
				fmt.Fprintln(out, "Updated")
				fmt.Fprintf(out, "Rebuild the cage to apply it with %s\n", rebuildCommand(r))
				return nil
			}
			fmt.Fprintln(out, "Updated, rebuilding the cage")
			// Hand back a rebuild that fails, the home already updated
			if err := rebuildCage(cmd, r); err != nil {
				return fmt.Errorf("updated the home, rebuild the cage to apply it with %s: %w", rebuildCommand(r), err)
			}
			return nil
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "apply without asking")
	return cmd
}

// targets are the parts an update brings up to date: every part by default, or the binary, the stack and
// the features named.
type targets struct {
	all, binary, stack bool
	features           []string
}

// readTargets reads the parts a command line names, and every part by default.
func readTargets(args []string) targets {
	// Take every part where the command leaves the parts unnamed
	if len(args) == 0 {
		return targets{all: true, binary: true, stack: true}
	}
	var t targets
	// Sort every named part into the binary, the stack or a feature
	for _, arg := range args {
		// Take the part the word names
		switch arg {
		case menu.CLI, "o3s":
			t.binary = true
		case "stack":
			t.stack = true
		default:
			t.features = append(t.features, arg)
		}
	}
	return t
}

// rest are the arguments that carry the update on in a new binary: the parts left once the binary is up to date,
// and empty where the binary was all the update named.
func (t targets) rest() []string {
	// Carry every part on where the command left the parts unnamed
	if t.all {
		return []string{}
	}
	var out []string
	// Carry the stack on where the command named it
	if t.stack {
		out = append(out, "stack")
	}
	return append(out, t.features...)
}

// narrow keeps the parts of a plan the update names, and turns away a feature missing from the plan.
func (t targets) narrow(p update.Plan) (update.Plan, error) {
	// Keep the whole plan where the command left the parts unnamed
	if t.all {
		return p, nil
	}
	// Leave the stack out where the command left the parts unnamed
	if !t.stack {
		p.Images, p.Files = nil, nil
	}
	var features []update.FeatureChange
	// Keep every feature the command names
	for _, name := range t.features {
		i := slices.IndexFunc(p.Features, func(fc update.FeatureChange) bool {
			return fc.Package == name || path.Base(fc.Package) == name || packageOfKey(name) == fc.Package
		})
		// Turn away a name the update finds current or missing
		if i < 0 {
			return update.Plan{}, fmt.Errorf("%w: %s is up to date or not installed, the names update takes are o3s, stack and the features it lists", ErrUsage, name)
		}
		features = append(features, p.Features[i])
	}
	p.Features = features
	return p, nil
}

// show prints every change an update makes, and warns on stderr about what it leaves for want of a store.
func show(out, errOut io.Writer, p update.Plan) {
	// Show every o3s image whose tag moves to this release
	for _, i := range p.Images {
		fmt.Fprintf(out, "%-14s %s -> %s\n", i.Name, i.Old, i.New)
	}
	// Head the stack's files with their folder
	if len(p.Files) > 0 {
		fmt.Fprintln(out, ".devcontainer/")
	}
	// Show every file of the stack that changes
	for _, f := range p.Files {
		mark := "~"
		// Mark a file the home lacks
		if f.New {
			mark = "+"
		}
		fmt.Fprintf(out, "  %s %s\n", mark, f.Path)
	}
	// Show every feature that changes
	for _, fc := range p.Features {
		line := fc.Package
		// Name a tag that moves
		if fc.OldTag != fc.NewTag {
			line += fmt.Sprintf("   %s -> %s", fc.OldTag, fc.NewTag)
		}
		say(out, line)
		// Show every host the feature needs anew
		for _, h := range fc.HostsAdded {
			say(out, fmt.Sprintf("  + %s:%s%s", h.Name, config.JoinPorts(registry.PortsOf(h)), buildNote(h)))
		}
		// Show every host the feature leaves
		for _, name := range fc.HostsDropped {
			say(out, "  - "+name)
		}
		// Show every variable the feature brings
		for _, e := range fc.EnvAdded {
			say(out, fmt.Sprintf("  + %s=%s", e.Name, e.Value))
		}
		// Show every variable that takes another value
		for _, e := range fc.EnvChanged {
			say(out, fmt.Sprintf("  ~ %s=%s -> %s", e.Name, e.Old, e.New))
		}
	}
	// Name every feature its store left as it was
	for _, w := range p.Warnings {
		warn(errOut, "%s", w)
	}
}

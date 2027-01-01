package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/registry"
	"github.com/agentic-software-engineers/o3s/internal/update"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// stackRetired is the release that drops the word stack, which update takes for image until then.
const stackRetired = "0.10.0"

// newUpdate builds the command that brings the binary, the home's image and its features up to date, all of them or the
// ones named.
func newUpdate() *cobra.Command {
	var yes, restart bool
	cmd := &cobra.Command{
		Use:   "update [cli|image|<feature>...]",
		Short: "Bring the cli, the home's image and its features up to date, all of them or the ones named",
		Args:  usage(cobra.ArbitraryArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			t := readTargets(args)
			out := cmd.OutOrStdout()
			// Name the word that takes the retired one's place
			if t.stack {
				warn(cmd.ErrOrStderr(), "update takes image for the word stack until %s drops it, and brings the home's VM image along", stackRetired)
			}
			// Bring the binary up first where the update takes it in
			if t.binary {
				done, err := selfUpdate(cmd.Context(), cmd.InOrStdin(), out, cmd.ErrOrStderr(), yes, t.rest())
				// Leave the home to the new binary, which carries the update on
				if err != nil || done {
					return err
				}
			}
			// End an update that takes in the binary alone
			if !t.image && len(t.features) == 0 && !t.all {
				return nil
			}
			r, err := currentHome()
			// Hand back a working folder that stays unknown
			if err != nil {
				return err
			}
			plan, err := update.Check(cmd.Context(), r.Path, r.InVM())
			// Hand back a home that fails to compare
			if err != nil {
				return err
			}
			plan, err = t.narrow(plan)
			// Hand back a name the update finds current or missing
			if err != nil {
				return err
			}
			m, swap, err := newVMImage(cmd.Context(), cmd.ErrOrStderr(), t)
			// Hand back a VM whose image stays unknown
			if err != nil {
				return err
			}
			reason := urgentReason(cmd.Context(), cmd.ErrOrStderr(), m, t)
			show(out, cmd.ErrOrStderr(), plan)
			// Show the VM's image where the release ships a new one
			if swap {
				fmt.Fprintf(out, "%-14s %s\n", "vm", "new image, at the VM's next start")
			}
			// Leave a home that already holds what the binary and its stores ship, offering the restart onto an urgent
			// image it has staged
			if plan.Empty() && !swap {
				// Offer the restart onto an urgent image the VM waits with
				if reason != "" {
					return offerRestart(cmd, m, reason, restart)
				}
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
			// Stage the VM's new image beside the one it boots, ahead of the home's files, so a failed stage leaves the home
			// as it was
			if swap {
				// Hand back an image that fails to stage, in the driver's words
				if _, err := m.d.Stage(cmd.Context(), m.name); err != nil {
					return m.failure("stage the new image of the VM", err)
				}
			}
			hosts, err := plan.Apply(r.Path)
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
			fmt.Fprintln(out, "Updated")
			// Name the rebuild where the home's files changed
			if !plan.Empty() {
				fmt.Fprintf(out, "Rebuild the cage to apply it with %s\n", rebuildCommand(r))
			}
			// Offer the restart onto an urgent image
			if reason != "" {
				return offerRestart(cmd, m, reason, restart)
			}
			// Name the restart that boots the VM's new image
			if swap {
				fmt.Fprintf(out, "The VM %s boots its new image at its next start, keeping the home's disk and projects and dropping changes made to its system outside them. Restart it with o3s cage stop and o3s cage start\n", m.name)
			}
			return nil
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "apply without asking")
	cmd.Flags().BoolVar(&restart, "restart", false, "restart a running VM onto a new image that carries an urgent fix, stopping the cage's work")
	return cmd
}

// targets are the parts an update brings up to date: every part by default, or the binary, the image and the features
// named. The image takes in the stack's images and files and the home's VM image, and stack marks an image named by the
// retired word.
type targets struct {
	all, binary, image, stack bool
	features                  []string
}

// readTargets reads the parts a command line names, and every part by default.
func readTargets(args []string) targets {
	// Take every part where the command leaves the parts unnamed
	if len(args) == 0 {
		return targets{all: true, binary: true, image: true}
	}
	var t targets
	// Sort every named part into the binary, the stack or a feature
	for _, arg := range args {
		// Take the part the word names
		switch arg {
		case menu.CLI, "o3s":
			t.binary = true
		case menu.Image:
			t.image = true
		case menu.Stack:
			t.image, t.stack = true, true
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
	// Carry the image on where the command named it
	if t.image {
		out = append(out, menu.Image)
	}
	return append(out, t.features...)
}

// narrow keeps the parts of a plan the update names, and turns away a feature missing from the plan.
func (t targets) narrow(p update.Plan) (update.Plan, error) {
	// Keep the whole plan where the command left the parts unnamed
	if t.all {
		return p, nil
	}
	// Leave the stack's images and files out where the command leaves the image unnamed
	if !t.image {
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
			return update.Plan{}, fmt.Errorf("%w: %s is up to date or not installed, the names update takes are o3s, image and the features it lists", ErrUsage, name)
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

// newVMImage finds the VM of a home whose image the update takes in, and reports whether the running release ships it
// a new image. A home without a VM, one whose VM a machine home keeps, or one whose VM is yet to be made, takes no new
// image, and one whose VM the image failed to come up on before keeps its image, with a warning.
func newVMImage(ctx context.Context, errOut io.Writer, t targets) (machine, bool, error) {
	// Leave the VM out where the update leaves the image
	if !t.image {
		return machine{}, false, nil
	}
	m, driven, err := homeMachine()
	// Take no image for a home without a VM, or one whose VM a machine home keeps
	if err != nil || !driven || leftToMachine(m.r.Engine) != nil {
		return m, false, err
	}
	swap, err := m.d.NewImage(ctx, m.name)
	// Take no image for a VM yet to be made, which its creation makes from the release's image, one the image failed on, one
	// that boots a later revision, or one whose release the registry holds no image of yet
	switch {
	case errors.Is(err, vm.ErrAbsent):
		return m, false, nil
	case errors.Is(err, vm.ErrRejected):
		warn(errOut, "%v, until a later release or revision ships another", err)
		return m, false, nil
	case errors.Is(err, vm.ErrEarlierRevision):
		warn(errOut, "%v", err)
		return m, false, nil
	case errors.Is(err, registry.ErrUnpublished):
		warn(errOut, "%v, so the VM keeps its image", err)
		return m, false, nil
	}
	return m, swap, err
}

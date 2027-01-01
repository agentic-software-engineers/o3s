package cli

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/need"
	"github.com/agentic-software-engineers/o3s/internal/registry"
	"github.com/agentic-software-engineers/o3s/internal/release"
	"github.com/agentic-software-engineers/o3s/internal/update"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// An update that names the image takes in the stack's images and files and the home's VM image.
func TestAnUpdateOfTheImageTakesInTheImage(t *testing.T) {
	got := readTargets([]string{menu.Image})

	// Require the image named, and the retired word left unmarked
	if !got.image || got.stack || got.binary || got.all {
		t.Errorf("readTargets(image) = %+v, want the image alone", got)
	}
}

// The retired word stack takes the image's place until the release that drops it, marked for the warning.
func TestTheWordStackTakesTheImagesPlace(t *testing.T) {
	got := readTargets([]string{menu.Stack, fixture.Feature})

	// Require the image named and marked as named by the retired word, the feature kept
	if !got.image || !got.stack || !slices.Equal(got.features, []string{fixture.Feature}) {
		t.Errorf("readTargets(stack) = %+v, want the image marked as stack and the feature", got)
	}
}

// A new binary carries the image on under its own word, whichever word named it.
func TestANewBinaryCarriesTheImageOnUnderItsOwnWord(t *testing.T) {
	got := readTargets([]string{menu.CLI, menu.Stack}).rest()

	// Require the image under its own word
	if !slices.Equal(got, []string{menu.Image}) {
		t.Errorf("rest() = %v, want [%s]", got, menu.Image)
	}
}

// An update that leaves the image unnamed leaves the stack's images and files as they are.
func TestAnUpdateWithoutTheImageLeavesTheStacksFiles(t *testing.T) {
	plan := aPlanWithTheStack()

	got, err := readTargets([]string{menu.CLI}).narrow(plan)

	// Require the stack's images and files left out
	if err != nil || len(got.Images) != 0 || len(got.Files) != 0 {
		t.Errorf("narrow() = %+v, %v, want no images or files", got, err)
	}
}

// aPlanWithTheStack is a plan that moves the cage's image and a file of the stack.
func aPlanWithTheStack() update.Plan {
	return update.Plan{
		Images: []home.ImageChange{{Name: fixture.Feature, Old: fixture.CageVersion, New: fixture.NewerCageVersion}},
		Files:  []home.FileChange{{Path: fixture.PlanFile}},
	}
}

// keptByMachine is a driver that leaves every home's VM to a machine home, and refuses to read its image.
type keptByMachine struct {
	vm.Driver
}

// Needs names the engine as one a machine home runs.
func (keptByMachine) Needs() []need.Need {
	return []need.Need{{Name: "engine", Err: vm.ErrOnMachine}}
}

// NewImage refuses the VM's image, which is the machine's to keep.
func (keptByMachine) NewImage(context.Context, string) (bool, error) { return false, vm.ErrOnMachine }

// A home whose VM a machine home keeps takes no image, the way the browser's home leaves its VM to a machine.
func TestAHomeWhoseVMAMachineKeepsTakesNoImage(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	before, kept := Drivers[homes.Browser]
	Drivers[homes.Browser] = keptByMachine{}
	t.Cleanup(func() {
		delete(Drivers, homes.Browser)
		// Give the driver that stood before back its place
		if kept {
			Drivers[homes.Browser] = before
		}
	})
	// Stop when the home stays unrecorded
	if err := homes.Save(homes.VMHome(homes.Default, homes.Browser)); err != nil {
		t.Fatalf("Setup: Save() = %v", err)
	}

	_, swap, err := newVMImage(t.Context(), io.Discard, targets{image: true})

	// Require no image and no failure
	if swap || err != nil {
		t.Errorf("newVMImage() = %v, %v, want no image and no failure", swap, err)
	}
}

// offering is a driver whose every home's VM runs here, and whose image for the VM is the answer it holds.
type offering struct {
	vm.Driver
	err error
}

// Needs names nothing missing, so the VM runs here.
func (offering) Needs() []need.Need { return nil }

// NewImage hands back the answer the driver holds.
func (o offering) NewImage(context.Context, string) (bool, error) { return false, o.err }

// A VM that the image failed on, that boots a later revision, or whose release the registry holds no image of yet takes
// no image and says why, while the rest of the update goes on.
func TestAVMThatTakesNoImageSaysWhy(t *testing.T) {
	tests := []error{vm.ErrRejected, vm.ErrEarlierRevision, fmt.Errorf("%s %w", release.VMImage, registry.ErrUnpublished)}
	// Offer each answer in turn
	for _, answer := range tests {
		t.Run(answer.Error(), func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			t.Chdir(t.TempDir())
			before, kept := Drivers[homes.Browser]
			Drivers[homes.Browser] = offering{err: answer}
			t.Cleanup(func() {
				delete(Drivers, homes.Browser)
				// Give the driver that stood before back its place
				if kept {
					Drivers[homes.Browser] = before
				}
			})
			// Stop when the home stays unrecorded
			if err := homes.Save(homes.VMHome(homes.Default, homes.Browser)); err != nil {
				t.Fatalf("Setup: Save() = %v", err)
			}
			var errOut strings.Builder

			_, swap, err := newVMImage(t.Context(), &errOut, targets{image: true})

			// Require no image, no failure, and the reason
			if swap || err != nil || !strings.Contains(errOut.String(), answer.Error()) {
				t.Errorf("newVMImage() = %v, %v, warns %q, want no image, no failure and %q", swap, err, errOut.String(), answer)
			}
		})
	}
}

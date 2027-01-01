package cli

import (
	"slices"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/update"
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

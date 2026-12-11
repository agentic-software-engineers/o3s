package vm

import (
	"bytes"
	"strings"
	"testing"

	"github.com/charmbracelet/x/exp/golden"
	"github.com/google/go-cmp/cmp"
)

// The template comes out with every pinned release filled in.
func TestTemplateFillsEveryPinnedRelease(t *testing.T) {
	got, err := Template()

	// Require a template free of the places that name a release
	if err != nil || bytes.Contains(got, []byte("@@")) {
		t.Errorf("Template() = %v, holds a place still unfilled %v", err, bytes.Contains(got, []byte("@@")))
	}
}

// The readiness probe checks the guest once per try and leaves the repeats to the VM manager.
func TestProbeChecksTheGuestOncePerTry(t *testing.T) {
	machine, err := Template()
	// Stop when the template fails to fill
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}

	_, probes, _ := strings.Cut(strings.ReplaceAll(string(machine), "\r\n", "\n"), "\nprobes:\n")

	golden.RequireEqual(t, "probes:\n"+probes)
}

// The pinned releases read past comments and blank lines.
func TestVersionsReadPastCommentsAndBlankLines(t *testing.T) {
	got := Versions()

	// Require every release the template names, each with a value
	for _, name := range []string{"UBUNTU_IMAGE_AMD64", "UBUNTU_IMAGE_AMD64_SHA256", "DOCKER_VERSION", "SYSBOX_VERSION"} {
		// Report a release that lacks a value
		if got[name] == "" {
			t.Errorf("Versions()[%q] is empty, want its pinned value", name)
		}
	}
}

// The pins hold the base image and the key pieces, and leave the rest of the packages to Ubuntu's live archive.
func TestVersionsLeaveTheRestToTheLiveArchive(t *testing.T) {
	got := Versions()

	// Look at every pin by its name
	for name := range got {
		// Report a pin that holds the archive at a moment
		if strings.Contains(name, "SNAPSHOT") {
			t.Errorf("Versions()[%q] = %q, want no pin of the archive", name, got[name])
		}
	}
}

// A place that names a release the pins lack is turned away by name.
func TestFillNamesAReleaseThePinsLack(t *testing.T) {
	got, err := fill([]byte("version @@KNOWN@@ and @@UNKNOWN@@"), map[string]string{"KNOWN": "1.0"})

	// Require the unknown name in the failure and no template
	if err == nil || got != nil || !bytes.Contains([]byte(err.Error()), []byte("UNKNOWN")) {
		t.Errorf("fill() = %q, %v, want a failure naming UNKNOWN", got, err)
	}
}

// Each place takes the value of the release it names.
func TestFillPutsEachReleaseInItsPlace(t *testing.T) {
	got, err := fill([]byte("a @@ONE@@ b @@TWO@@"), map[string]string{"ONE": "1", "TWO": "2"})

	// Require both values in their places
	if diff := cmp.Diff("a 1 b 2", string(got)); err != nil || diff != "" {
		t.Errorf("fill() = %v (-want +got):\n%s", err, diff)
	}
}

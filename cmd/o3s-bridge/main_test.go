package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/broker"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// An empty or unknown command line, or a command with the wrong arguments, is turned away with the usage.
func TestRunTurnsAwayAnUnknownCommandLine(t *testing.T) {
	tests := map[string][]string{
		"no command":           nil,
		"unknown command":      {"open"},
		"connect lacking port": {"connect", fixture.Host},
		"serve with arguments": {"serve", "extra"},
		"copy lacking folder":  {"copy"},
	}
	// Try each command line on its own
	for label, args := range tests {
		t.Run(label, func(t *testing.T) {
			err := run(t.Context(), args, strings.NewReader(""), io.Discard, io.Discard)

			// Require the usage
			if !errors.Is(err, errUsage) {
				t.Errorf("run(%q) = %v, want errUsage", args, err)
			}
		})
	}
}

// The bridge copies itself into the folder the copy names, as the stack's tool service hands it to the cage.
func TestRunCopiesTheBridgeIntoTheFolder(t *testing.T) {
	dir := t.TempDir()
	exe, _ := os.Executable()

	err := run(t.Context(), []string{"copy", dir}, strings.NewReader(""), io.Discard, io.Discard)

	_, statErr := os.Stat(filepath.Join(dir, filepath.Base(exe)))
	// Require the bridge in the folder
	if err != nil || statErr != nil {
		t.Errorf("run(copy) = %v, copy = %v, want the bridge in %s", err, statErr, dir)
	}
}

// The bridge links each credential helper's name to its copy, the names the helpers' protocols look for.
func TestRunLinksTheCredentialHelpersToTheCopy(t *testing.T) {
	dir := t.TempDir()

	err := run(t.Context(), []string{"copy", dir}, strings.NewReader(""), io.Discard, io.Discard)

	// Require every helper's name in the folder
	for _, name := range []string{broker.GitProgram, broker.DockerProgram} {
		_, linkErr := os.Readlink(filepath.Join(dir, name))
		// Report a helper the folder lacks
		if err != nil || linkErr != nil {
			t.Errorf("run(copy) = %v, %s = %v, want a link to the bridge", err, name, linkErr)
		}
	}
}

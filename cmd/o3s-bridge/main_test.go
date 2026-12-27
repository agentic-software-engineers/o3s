package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/broker"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/jobcall"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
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

// The bridge links each credential helper's name and the job command's name to its copy, the names the helpers'
// protocols and the cage's tools look for.
func TestRunLinksTheCredentialHelpersToTheCopy(t *testing.T) {
	dir := t.TempDir()

	err := run(t.Context(), []string{"copy", dir}, strings.NewReader(""), io.Discard, io.Discard)

	// Require every helper's name and the job command's in the folder
	for _, name := range []string{broker.GitProgram, broker.DockerProgram, jobcall.Program} {
		_, linkErr := os.Readlink(filepath.Join(dir, name))
		// Report a helper the folder lacks
		if err != nil || linkErr != nil {
			t.Errorf("run(copy) = %v, %s = %v, want a link to the bridge", err, name, linkErr)
		}
	}
}

// The bridge keeps npm's and pip's credentials in the folder it names from the moment it serves, before the host's
// sockets answer.
func TestServeKeepsTheCredentialsFromItsStart(t *testing.T) {
	dir, credentials := t.TempDir(), filepath.Join(t.TempDir(), "credentials")
	config := filepath.Join(dir, "o3s.json")
	// Stop when the allowlist stays unwritten
	if err := os.WriteFile(config, []byte(`{"stores": [], "hosts": [{"name": "`+fixture.Host+`", "ports": [443], "secrets": [{"name": "`+fixture.Secret+`", "helper": ["npm"]}], "neededBy": {"run": ["user"]}}]}`), 0o600); err != nil {
		t.Fatalf("Setup: write the allowlist = %v", err)
	}
	t.Setenv(broker.ConfigVariable, config)
	filled := filepath.Join(dir, secrets.FilledFile)
	// Stop when the list of filled secrets stays unwritten
	if err := os.WriteFile(filled, []byte(fixture.Secret+"="+fixture.SecretMarker+"\n"), 0o600); err != nil {
		t.Fatalf("Setup: write the list = %v", err)
	}
	t.Setenv(broker.FilledVariable, filled)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	_ = run(ctx, []string{"serve", "-sockets", filepath.Join(dir, "absent"), "-credentials", credentials}, strings.NewReader(""), io.Discard, io.Discard)

	got, err := os.ReadFile(filepath.Join(credentials, broker.NpmrcFile))
	// Require npm's file with the bound registry and its secret's marker
	if err != nil || !strings.Contains(string(got), fixture.Host) || !strings.Contains(string(got), fixture.SecretMarker) {
		t.Errorf("npmrc = %q, %v, want %s with %s in it", got, err, fixture.Host, fixture.SecretMarker)
	}
}

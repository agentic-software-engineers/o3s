package sshconfig_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/sshconfig"
)

// pattern is the include the tests ask for, a glob over the configs a VM manager writes.
const pattern = "/data/vm/*/ssh.config"

// line is the include the tests expect in the config.
const line = `Include "` + pattern + `"`

// written ensures the include in a config that holds the text given, and hands back what the config holds after.
func written(t *testing.T, before string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), ".ssh", "config")
	// Write the config the test starts from, where it gives one
	if before != "" {
		// Stop when the config's folder fails to appear
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatalf("Setup: %v", err)
		}
		// Stop when the config stays unwritten
		if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
			t.Fatalf("Setup: %v", err)
		}
	}

	err := sshconfig.EnsureInclude(path, pattern)

	// Stop when the include stays unwritten
	if err != nil {
		t.Fatalf("EnsureInclude() = %v", err)
	}
	data, _ := os.ReadFile(path)
	return string(data)
}

// A missing config comes into being with the include alone, readable by its owner alone.
func TestEnsureIncludeWritesAFreshConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".ssh", "config")

	err := sshconfig.EnsureInclude(path, pattern)

	data, _ := os.ReadFile(path)
	info, statErr := os.Stat(path)
	// Require the include alone in a file its owner keeps to itself
	if err != nil || statErr != nil || string(data) != line+"\n" || info.Mode().Perm() != 0o600 {
		t.Errorf("EnsureInclude() = %v, config %q, mode %v, want %q at 0600", err, data, info.Mode().Perm(), line+"\n")
	}
}

// The include goes ahead of the first host block, where ssh reads it for every host.
func TestEnsureIncludeGoesAheadOfTheFirstHost(t *testing.T) {
	got := written(t, "ServerAliveInterval 30\n\nHost example\n  User me\n")

	// Require the include after the global lines and before the host block
	if want := "ServerAliveInterval 30\n\n" + line + "\n\nHost example\n  User me\n"; got != want {
		t.Errorf("config = %q, want %q", got, want)
	}
}

// A config that already holds the include, quoted or plain, keeps it once.
func TestEnsureIncludeKeepsAnIncludeOnce(t *testing.T) {
	tests := map[string]string{
		"quoted": line + "\n\nHost example\n",
		"plain":  "Include " + pattern + "\n\nHost example\n",
	}
	// Ensure the include in every config
	for name, before := range tests {
		got := written(t, before)

		// Require the config as it was
		if got != before {
			t.Errorf("%s: config = %q, want it unchanged %q", name, got, before)
		}
	}
}

// Ensuring the include twice leaves one include.
func TestEnsureIncludeTwiceWritesItOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".ssh", "config")
	// Stop when the first run fails
	if err := sshconfig.EnsureInclude(path, pattern); err != nil {
		t.Fatalf("Setup: EnsureInclude() = %v", err)
	}

	err := sshconfig.EnsureInclude(path, pattern)

	data, _ := os.ReadFile(path)
	// Require the include once
	if err != nil || strings.Count(string(data), "Include") != 1 {
		t.Errorf("EnsureInclude() twice = %v, config %q, want one include", err, data)
	}
}

// A config that links to a file elsewhere, as dotfiles often do, gains the include in that file and stays a link.
func TestEnsureIncludeWritesThroughALink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "dotfiles", "ssh_config")
	path := filepath.Join(dir, ".ssh", "config")
	// Lay out both folders of the linked config
	for _, d := range []string{filepath.Dir(target), filepath.Dir(path)} {
		// Stop when a folder fails to appear
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatalf("Setup: %v", err)
		}
	}
	// Stop when the linked file stays unwritten
	if err := os.WriteFile(target, []byte("Host example\n"), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Stop when the link fails to appear
	if err := os.Symlink(target, path); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	err := sshconfig.EnsureInclude(path, pattern)

	data, _ := os.ReadFile(target)
	info, lerr := os.Lstat(path)
	// Require the include in the linked file and the link in place
	if err != nil || lerr != nil || !strings.HasPrefix(string(data), line) || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("EnsureInclude() = %v, target %q, link mode %v, want the include in the target behind the link", err, data, info.Mode())
	}
}

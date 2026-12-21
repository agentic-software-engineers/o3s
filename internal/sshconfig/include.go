// Package sshconfig writes the SSH host entry of each home's VM and keeps the user's SSH config including them.
package sshconfig

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
)

// EnsureInclude makes the SSH config at path include the files the pattern names, ahead of its first host block, where
// ssh reads it for every host. A config that already includes the pattern, quoted or plain, stays as it is, a linked
// one gains it in the file it links to, and a missing one comes into being, readable by its owner alone.
func EnsureInclude(path, pattern string) error {
	// Write through a config that links to a file elsewhere, which keeps the link in place
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
	data, err := os.ReadFile(path)
	// Hand back a config that fails to read for a reason other than its absence
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	// Start a missing or empty config without lines
	if len(data) == 0 {
		lines = nil
	}
	// Keep a config that already includes the pattern
	for _, l := range lines {
		// Stop at the first line that includes the pattern
		if includes(l, pattern) {
			return nil
		}
	}
	at := len(lines)
	// Find the first host block, which the include goes ahead of
	for i, l := range lines {
		// Mark the line that opens a host block
		if f := strings.Fields(l); len(f) > 0 && (strings.EqualFold(f[0], "Host") || strings.EqualFold(f[0], "Match")) {
			at = i
			break
		}
	}
	var out []string
	out = append(out, lines[:at]...)
	// Set the include apart from the lines above it
	if len(out) > 0 && out[len(out)-1] != "" {
		out = append(out, "")
	}
	out = append(out, `Include "`+pattern+`"`)
	// Set the include apart from the host block below it
	if at < len(lines) && lines[at] != "" {
		out = append(out, "")
	}
	out = append(out, lines[at:]...)
	// Hand back a folder for the config that fails to appear
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return atomicfile.Write(path, []byte(strings.Join(out, "\n")+"\n"), 0o600)
}

// includes reports whether a config line includes the pattern, quoted or plain.
func includes(line, pattern string) bool {
	f := strings.Fields(line)
	// Look at include lines alone
	if len(f) < 2 || !strings.EqualFold(f[0], "Include") {
		return false
	}
	// Take a line that names the pattern alone, which may hold spaces
	if strings.Trim(strings.TrimSpace(strings.TrimSpace(line)[len(f[0]):]), `"`) == pattern {
		return true
	}
	// Look for the pattern among the files the line names
	for _, token := range f[1:] {
		// Take a file that matches the pattern
		if strings.Trim(token, `"`) == pattern {
			return true
		}
	}
	return false
}

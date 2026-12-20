// Package selfcopy lets a program copy itself into a folder another container mounts, as a stack's short-lived service
// hands a tool from its own image to the container that runs it.
package selfcopy

import (
	"os"
	"path/filepath"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
)

// Into copies the running program into the folder under its own name, open to run and read for every user, in a single
// step that replaces an earlier copy, and leaves the folder to the program alone.
func Into(dir string) error {
	exe, err := os.Executable()
	// Hand back a program whose path stays unknown
	if err != nil {
		return err
	}
	data, err := os.ReadFile(exe)
	// Hand back a program that fails to read
	if err != nil {
		return err
	}
	name := filepath.Base(exe)
	// Hand back a copy that fails to land
	if err := atomicfile.Write(filepath.Join(dir, name), data, 0o555); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	// Hand back a folder that fails to list
	if err != nil {
		return err
	}
	// Clear every other entry, a tool an earlier image named otherwise among them
	for _, e := range entries {
		// Keep the program's own copy
		if e.Name() == name {
			continue
		}
		// Hand back an entry that stays
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

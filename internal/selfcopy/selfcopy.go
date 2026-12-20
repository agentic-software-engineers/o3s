// Package selfcopy lets a program copy itself into a folder another container mounts, as a stack's short-lived service
// hands a tool from its own image to the container that runs it.
package selfcopy

import (
	"os"
	"path/filepath"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
)

// Into copies the running program into the folder under its own name, open to run and read for every user, in a single
// step that replaces an earlier copy and leaves every other entry of the folder as it is.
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
	return atomicfile.Write(filepath.Join(dir, filepath.Base(exe)), data, 0o555)
}

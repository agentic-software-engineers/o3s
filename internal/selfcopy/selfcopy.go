// Package selfcopy lets a program copy itself into a folder another container mounts, as a stack's short-lived service
// hands a tool from its own image to the container that runs it.
package selfcopy

import (
	"os"
	"path/filepath"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
)

// Into copies the running program into the folder under its own name, open to run and read for every user, in a single
// step that replaces an earlier copy and leaves every other entry of the folder as it is. Each further name becomes a
// link to that copy, so the program runs under it too.
func Into(dir string, names ...string) error {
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
	own := filepath.Base(exe)
	// Hand back a copy that fails to land
	if err := atomicfile.Write(filepath.Join(dir, own), data, 0o555); err != nil {
		return err
	}
	// Link each further name to the copy beside it
	for _, name := range names {
		// Hand back a link that fails to land
		if err := link(dir, own, name); err != nil {
			return err
		}
	}
	return nil
}

// link points a name in a folder at a target beside it, in a single step that replaces an earlier entry of that name.
func link(dir, target, name string) error {
	tmp := filepath.Join(dir, "."+name+".link")
	_ = os.Remove(tmp)
	// Hand back a link that fails to form
	if err := os.Symlink(target, tmp); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, name))
}

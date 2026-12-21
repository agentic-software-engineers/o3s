package release

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
)

// asideTries is how many old names a Windows binary tries before it gives up, each taken by an earlier binary a
// process still runs.
const asideTries = 100

// Replace puts a new binary at a binary's path, so the running process keeps its own. Windows keeps a running
// program's file in place but lets it be renamed, so there the binary moves aside to a hidden old name first, and
// Clean removes it on the next run. Every other system takes the new binary in a single step.
func Replace(p Platform, path, src string) error {
	data, err := os.ReadFile(src)
	// Hand back a new binary that fails to read
	if err != nil {
		return err
	}
	// Take the new binary in a single step where the system lets a running program's file go
	if !p.Windows() {
		return atomicfile.Write(path, data, 0o755)
	}
	return moveAside(path, data)
}

// Clean removes the old binaries earlier updates moved aside beside a Windows binary, keeping those a process still
// runs for a later run.
func Clean(p Platform, path string) {
	// Leave other systems, whose updates move nothing aside, and a binary whose path stays unknown
	if !p.Windows() || path == "" {
		return
	}
	clean(path)
}

// clean removes every old binary beside a binary that no process holds.
func clean(path string) {
	old, _ := filepath.Glob(filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".*old"))
	// Remove every old binary that names this one
	for _, o := range old {
		_ = os.Remove(o)
	}
}

// moveAside writes the new binary beside the binary, moves the binary aside to a free old name and the new one into
// its place, and removes the old one, hiding it where a running process keeps it.
func moveAside(path string, data []byte) error {
	next := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".new")
	// Hand back a new binary that fails to land beside the binary
	if err := atomicfile.Write(next, data, 0o755); err != nil {
		return err
	}
	defer os.Remove(next)
	old, err := aside(path)
	// Hand back a binary whose old names are all held
	if err != nil {
		return err
	}
	err = os.Rename(path, old)
	moved := err == nil
	// Hand back a binary that stays where it is, apart from one the folder lacks
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	// Bring the binary back where the new one fails to take its place
	if err := os.Rename(next, path); err != nil {
		// Leave the folder as it was where it lacked the binary
		if !moved {
			return err
		}
		return errors.Join(err, os.Rename(old, path))
	}
	// Hide the old binary where a running process keeps it, for the next run to remove
	if moved && os.Remove(old) != nil {
		_ = hide(old)
	}
	return nil
}

// aside finds the old name a binary moves aside to, once the old binaries no process holds are gone: .<name>.old,
// which install.ps1 moves a running binary to as well, and .<name>.<n>.old while an earlier one is held.
func aside(path string) (string, error) {
	clean(path)
	dir, name := filepath.Split(path)
	// Try every old name in turn
	for n := range asideTries {
		old := filepath.Join(dir, fmt.Sprintf(".%s.%d.old", name, n))
		// Name the first old binary as install.ps1 names it
		if n == 0 {
			old = filepath.Join(dir, "."+name+".old")
		}
		// Take the first name no file holds
		if _, err := os.Lstat(old); errors.Is(err, fs.ErrNotExist) {
			return old, nil
		}
	}
	return "", fmt.Errorf("%s keeps %d earlier binaries that still run, end them and update again", path, asideTries)
}

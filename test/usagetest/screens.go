package usagetest

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Keep writes a screen of a walk of the menu to root, in the folder of its setup and path, named by its step, so a
// run leaves the screens a user saw as evidence. An empty root keeps nothing.
func Keep(root string, s Setup, path, step int, screen string) error {
	// Keep nothing where no folder is named
	if root == "" {
		return nil
	}
	dir := filepath.Join(root, s.Name(), fmt.Sprintf("%04d", path))
	// Hand back a folder that stays uncreated
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, fmt.Sprintf("%02d.ansi", step)), []byte(screen), 0o600)
}

// NamePaths writes the paths of a walk to root, in the folder of its setup, each line its index and the path as the
// trail reads it, so the folders of the screens read without the code. An empty root writes nothing.
func NamePaths(root string, s Setup, lines []string) error {
	// Write nothing where no folder is named
	if root == "" {
		return nil
	}
	dir := filepath.Join(root, s.Name())
	// Hand back a folder that stays uncreated
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	var b strings.Builder
	// Name every path by its index
	for i, line := range lines {
		fmt.Fprintf(&b, "%04d\t%s\n", i, line)
	}
	return os.WriteFile(filepath.Join(dir, "paths.txt"), []byte(b.String()), 0o600)
}

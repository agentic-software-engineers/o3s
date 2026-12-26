// Package atomicfile puts files in place in a single step, so a reader always finds one whole.
package atomicfile

import (
	"errors"
	"os"
	"path/filepath"
)

// Write replaces a file with the data given, open to those the mode names.
func Write(path string, data []byte, perm os.FileMode) error {
	return place(path, data, perm, os.Rename)
}

// Create makes a file with the data given, open to those the mode names, where the path is yet to hold one. The file
// appears whole or stays as it was, and a path that already holds a file hands back an error that matches
// fs.ErrExist, so of several callers at once exactly one creates it.
func Create(path string, data []byte, perm os.FileMode) error {
	return place(path, data, perm, os.Link)
}

// place writes the data to a temporary file beside the path, open to those the mode names, and puts it at the path.
func place(path string, data []byte, perm os.FileMode, put func(tmp, path string) error) error {
	tmp, err := createTemp(filepath.Dir(path), "."+filepath.Base(path)+".", perm)
	// Hand back a folder that refuses a new file
	if err != nil {
		return err
	}
	// Clean up the temporary file whenever it stays behind
	defer os.Remove(tmp.Name())
	// Open the file to those the mode names
	if err := tmp.Chmod(perm); err != nil {
		return errors.Join(err, tmp.Close())
	}
	// Hand back a write that fails part way
	if _, err := tmp.Write(data); err != nil {
		return errors.Join(err, tmp.Close())
	}
	// Hand back a file that fails to close
	if err := tmp.Close(); err != nil {
		return err
	}
	return put(tmp.Name(), path)
}

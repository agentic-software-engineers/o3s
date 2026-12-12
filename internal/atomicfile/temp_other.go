//go:build !windows

package atomicfile

import "os"

// createTemp makes a new file in a folder, named by the prefix and a random suffix, which the mode opens afterwards.
func createTemp(dir, prefix string, _ os.FileMode) (*os.File, error) {
	return os.CreateTemp(dir, prefix+"*")
}

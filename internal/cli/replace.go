//go:build !js

package cli

import (
	"os"
	"syscall"
)

// replaceProcess turns the running process into another binary with the arguments given.
func replaceProcess(path string, args []string) error {
	return syscall.Exec(path, args, os.Environ())
}

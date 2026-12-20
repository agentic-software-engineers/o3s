// Package vm runs the VM an o3s home lives in, with the engine each host system runs natively.
package vm

import (
	"path/filepath"

	"github.com/agentic-software-engineers/o3s/internal/paths"
)

// vmDir is the folder that holds a VM's disk, seed, sockets and logs.
func vmDir(name string) string {
	return filepath.Join(paths.VMs(), name)
}

// Logs lists every log the VM's folder holds, such as the engine's own and the serial console's, by their paths.
func Logs(name string) ([]string, error) {
	return filepath.Glob(filepath.Join(vmDir(name), "*.log"))
}

// SerialLog is the log of the VM's serial console, which every engine keeps and which tells how far the guest came.
func SerialLog(name string) string {
	return filepath.Join(vmDir(name), serialLog)
}

//go:build !unix

package tui

import "syscall"

// detached leaves a captured command's process as the system starts it, where a terminal's drawing stays apart from
// the processes on it already.
func detached() *syscall.SysProcAttr {
	return nil
}

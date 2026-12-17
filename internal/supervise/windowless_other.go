//go:build !windows

package supervise

import "syscall"

// windowless starts a program as it is, on a system whose programs open no window of their own.
func windowless() *syscall.SysProcAttr {
	return nil
}

//go:build unix

package tui

import "syscall"

// detached starts a captured command in a session of its own, without the menu's terminal as its controlling one, so
// nothing the command starts changes how that terminal draws.
func detached() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}

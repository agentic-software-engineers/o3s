package supervise

import (
	"syscall"

	"golang.org/x/sys/windows"
)

// windowless starts a console program on a console without a window, which the programs it starts share.
func windowless() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
}

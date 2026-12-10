//go:build linux || darwin || windows

package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/agentic-software-engineers/o3s/internal/sshproxy"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// handOver carries SSH's connection to the SSH of a VM that runs in this system's own engine over the VM's vsock
// device, and reports whether the VM is one of the engine's.
func handOver(ctx context.Context, name string, in io.Reader, out io.Writer) (bool, error) {
	d := vm.Native{}
	status, err := d.Status(ctx, name)
	// Leave a VM the engine lacks to its own manager, and hand back a state that stays unknown
	if err != nil || status == "Absent" {
		return false, err
	}
	c, err := d.Vsock(name).Connect(ctx, vm.GuestSSHPort)
	// Hand back a VM whose SSH stays out of reach
	if err != nil {
		return true, fmt.Errorf("reach the SSH of VM %s: %w", name, err)
	}
	return true, sshproxy.Carry(c, in, out)
}

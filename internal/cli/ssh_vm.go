//go:build linux || darwin || windows || js

package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/agentic-software-engineers/o3s/internal/sshproxy"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// handOver carries SSH's connection to the SSH of a VM that runs in this system's own engine, over the VM's vsock
// device.
func handOver(ctx context.Context, name string, in io.Reader, out io.Writer) error {
	c, err := vm.Native{}.Vsock(name).Connect(ctx, vm.GuestSSHPort)
	// Hand back a VM whose SSH stays out of reach
	if err != nil {
		return fmt.Errorf("reach the SSH of VM %s: %w", name, err)
	}
	return sshproxy.Carry(c, in, out)
}

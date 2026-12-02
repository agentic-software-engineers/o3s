package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/agentic-software-engineers/o3s/internal/sshproxy"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// handOver connects to the SSH of a VM that runs in Cloud Hypervisor through its vsock device and hands SSH the
// connection, and reports whether the VM is one of the hypervisor's.
func handOver(ctx context.Context, name string, out io.Writer) (bool, error) {
	d := vm.CloudHypervisor{}
	status, err := d.Status(ctx, name)
	// Leave a VM the hypervisor lacks to its own engine, and hand back a state that stays unknown
	if err != nil || status == "Absent" {
		return false, err
	}
	f, ok := out.(*os.File)
	// Turn away an output other than the socket SSH reads the connection from
	if !ok {
		return true, errors.New("ssh-proxy hands its connection to SSH, which runs it with ProxyUseFdpass")
	}
	c, err := d.Vsock(name).Connect(ctx, vm.GuestSSHPort)
	// Hand back a VM whose SSH stays out of reach
	if err != nil {
		return true, fmt.Errorf("reach the SSH of VM %s: %w", name, err)
	}
	defer c.Close()
	return true, sshproxy.Hand(c, f)
}

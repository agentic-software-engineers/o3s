//go:build unix

package vm

import (
	"context"

	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// ReadyPort is the vsock port on which a home's VM tells the host that it is up.
const ReadyPort uint32 = 2410

// Driver runs a home's VM through its life, each VM known by its name, on one engine.
type Driver interface {
	Inspector
	// Create makes the VM's disk and seed, and leaves a VM that already exists as it is.
	Create(ctx context.Context, m Machine) error
	// Start boots the VM, which keeps running after the caller ends.
	Start(ctx context.Context, name string) error
	// Stop asks the VM to power off, waits for it, and ends it where it keeps running.
	Stop(ctx context.Context, name string) error
	// Delete stops the VM and removes every file it has.
	Delete(ctx context.Context, name string) error
	// Vsock is the host side of the VM's vsock device, beside whose socket the host serves each port.
	Vsock(name string) relay.VsockHost
}

// Machine is what a home's VM is made with.
type Machine struct {
	// Name names the VM, its folder and its host name.
	Name string
	// CPUs is how many processors the VM sees.
	CPUs int
	// Memory and Disk are the sizes of the VM's memory and disk, in bytes.
	Memory, Disk int64
	// Key is the public key the VM's user takes for SSH.
	Key string
}

// CloudHypervisor is a driver on every Unix host system.
var _ Driver = CloudHypervisor{}

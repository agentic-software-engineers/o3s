//go:build unix && !linux

package vm

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/need"
	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// errLinuxOnly marks a host system other than Linux, which runs a home's VM with its own engine.
var errLinuxOnly = errors.New("a home's VM runs in Cloud Hypervisor on Linux alone")

// CloudHypervisor stands for the Linux engine on the other host systems, where each of its steps reports that it
// belongs to Linux.
type CloudHypervisor struct {
	// Proxy is the o3s an SSH client runs to reach the VM.
	Proxy string
}

// CloudHypervisor is a driver on the other Unix host systems.
var _ Driver = CloudHypervisor{}

// Engine names the engine homes record for this driver.
func (CloudHypervisor) Engine() string { return homes.CloudHypervisor }

// Needs names the Linux machine the engine belongs to.
func (CloudHypervisor) Needs() []need.Need {
	return []need.Need{{Name: "/dev/kvm", Says: "needs /dev/kvm: install o3s on a Linux machine", Err: errLinuxOnly}}
}

// Create reports that the engine belongs to Linux.
func (CloudHypervisor) Create(context.Context, Machine) error { return errLinuxOnly }

// Start reports that the engine belongs to Linux.
func (CloudHypervisor) Start(context.Context, string) error { return errLinuxOnly }

// NewImage reports that the engine belongs to Linux.
func (CloudHypervisor) NewImage(context.Context, string) (bool, error) { return false, errLinuxOnly }

// Waiting reports that the engine belongs to Linux.
func (CloudHypervisor) Waiting(context.Context, string) (Waiting, error) {
	return Waiting{}, errLinuxOnly
}

// Staged reports that the engine belongs to Linux.
func (CloudHypervisor) Staged(context.Context, string) (time.Time, error) {
	return time.Time{}, errLinuxOnly
}

// Stage reports that the engine belongs to Linux.
func (CloudHypervisor) Stage(context.Context, string) (bool, error) { return false, errLinuxOnly }

// Exec reports that the engine belongs to Linux.
func (CloudHypervisor) Exec(context.Context, string, io.Reader, io.Writer, io.Writer, ...string) error {
	return errLinuxOnly
}

// Stop reports that the engine belongs to Linux.
func (CloudHypervisor) Stop(context.Context, string) error { return errLinuxOnly }

// Status reports that the engine belongs to Linux.
func (CloudHypervisor) Status(context.Context, string) (string, error) { return "", errLinuxOnly }

// Delete reports that the engine belongs to Linux.
func (CloudHypervisor) Delete(context.Context, string) error { return errLinuxOnly }

// Vsock is the host side of the VM's vsock device, which the engine leaves empty here.
func (CloudHypervisor) Vsock(string) relay.VsockHost { return relay.VsockHost{} }

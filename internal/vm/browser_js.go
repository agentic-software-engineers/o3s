package vm

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/need"
	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// ErrBrowser names a step that needs a machine of its own, which a home kept in the browser leaves to the CLI.
var ErrBrowser = fmt.Errorf("the browser keeps the home's files, and %w", ErrOnMachine)

// Browser keeps a home's files in the browser and leaves its VM to a machine, answering every step that needs the VM.
type Browser struct{}

// Native is the driver this host system runs a home's VM with.
type Native = Browser

// Browser is a driver in the browser.
var _ Driver = Browser{}

// Engine names the engine homes record for this driver.
func (Browser) Engine() string { return homes.Browser }

// Needs names the hypervisor a home kept in the browser leaves to a machine.
func (Browser) Needs() []need.Need {
	return []need.Need{{Name: "Hypervisor", Says: "needs a hypervisor: install o3s on Linux with KVM, macOS or Windows with Hyper-V", Err: ErrBrowser}}
}

// Create leaves the VM to a machine.
func (Browser) Create(context.Context, Machine) error { return ErrBrowser }

// Start leaves the VM to a machine.
func (Browser) Start(context.Context, string) error { return ErrBrowser }

// Exec leaves the VM's commands to a machine.
func (Browser) Exec(context.Context, string, io.Reader, io.Writer, io.Writer, ...string) error {
	return ErrBrowser
}

// NewImage leaves the VM's image to a machine.
func (Browser) NewImage(context.Context, string) (bool, error) { return false, ErrBrowser }

// Waiting leaves the VM's image to a machine.
func (Browser) Waiting(context.Context, string) (Waiting, error) { return Waiting{}, ErrBrowser }

// Staged leaves the VM's image to a machine.
func (Browser) Staged(context.Context, string) (time.Time, error) { return time.Time{}, ErrBrowser }

// Stage leaves the VM's image to a machine.
func (Browser) Stage(context.Context, string) (bool, error) { return false, ErrBrowser }

// Stop leaves the VM to a machine.
func (Browser) Stop(context.Context, string) error { return ErrBrowser }

// Delete leaves the VM to a machine.
func (Browser) Delete(context.Context, string) error { return ErrBrowser }

// Status reads a VM the browser never runs as absent.
func (Browser) Status(context.Context, string) (string, error) { return StatusAbsent, nil }

// Vsock is the vsock of a VM the browser never runs.
func (Browser) Vsock(string) relay.VsockHost { return relay.VsockHost{} }

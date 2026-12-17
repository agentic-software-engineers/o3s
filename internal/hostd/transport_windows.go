//go:build windows

package hostd

import (
	"errors"

	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// errVMOnly reports a home outside a VM, where every home on Windows runs in its VM, whose driver carries the cage's
// connections.
var errVMOnly = errors.New("a home on Windows runs in its VM, whose driver carries the cage's connections")

// transport reports that this system carries the cage's connections through the VM's driver alone.
func transport(string) (relay.Transport, error) {
	return nil, errVMOnly
}

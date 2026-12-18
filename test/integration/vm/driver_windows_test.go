//go:build integration

package vm_test

import (
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// aDriver hands back the driver that runs a home's VM on Windows, which reaches the VM through this o3s.
func aDriver(t *testing.T) vm.Driver {
	t.Helper()
	return vm.HCS{Proxy: anO3s(t)}
}

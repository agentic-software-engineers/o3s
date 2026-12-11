//go:build unix

package vmtest_test

import (
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/vm/vmtest"
)

// The fake shell runs commands the way every driver's shell does.
func TestLocalHoldsTheShellContract(t *testing.T) {
	vmtest.ExecContract(t, vmtest.Local{}, fixture.VMName)
}

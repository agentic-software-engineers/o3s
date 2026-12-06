package size_test

import (
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/size"
)

// A home's VM takes the host's processors up to four, leaving the host one of its own.
func TestVMCPUsLeaveTheHostACore(t *testing.T) {
	for _, tc := range []struct{ host, want int }{{1, 1}, {2, 1}, {4, 3}, {8, 4}, {16, 4}} {
		// Require the VM's share of the host's processors
		if got := size.VMCPUs(tc.host); got != tc.want {
			t.Errorf("VMCPUs(%d) = %d, want %d", tc.host, got, tc.want)
		}
	}
}

// The cage's processor limit takes the machine's processors up to four, within what the machine offers.
func TestCageCPUsFitTheMachine(t *testing.T) {
	for _, tc := range []struct{ machine, want int }{{1, 1}, {2, 2}, {3, 3}, {4, 4}, {16, 4}} {
		// Require a limit the machine can grant
		if got := size.CageCPUs(tc.machine); got != tc.want {
			t.Errorf("CageCPUs(%d) = %d, want %d", tc.machine, got, tc.want)
		}
	}
}

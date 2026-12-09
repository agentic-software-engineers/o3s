package size

import (
	"runtime"

	"github.com/pbnjay/memory"
)

// Host reads what the machine o3s runs on offers, its memory zero where the system keeps it hidden.
func Host() Machine {
	return Machine{CPUs: runtime.NumCPU(), Memory: int64(memory.TotalMemory())} //nolint:gosec // a machine's memory stays far below the largest signed size
}

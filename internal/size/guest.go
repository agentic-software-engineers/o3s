package size

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// memoryBlocks is where the kernel lists the guest's memory in blocks, as memory hotplug describes them in the
// kernel's admin guide.
const memoryBlocks = "/sys/devices/system/memory"

// Guest reads what the home's VM o3s runs in offers: its processors, and the whole memory the VM was given, which
// its kernel counts short of what it keeps back for itself.
func Guest() Machine {
	return guestIn(memoryBlocks)
}

// guestIn reads what a home's VM offers from the memory blocks under a folder, the memory its kernel counts where the
// blocks stay unread.
func guestIn(dir string) Machine {
	vm := Host()
	vm.Name = "the home's VM"
	// Take the memory of the online blocks where the kernel lists them
	if memory := online(dir); memory > 0 {
		vm.Memory = memory
	}
	return vm
}

// online sums the memory of the online blocks under a folder, as lsmem sums them, and zero where they stay unread.
func online(dir string) int64 {
	raw, err := os.ReadFile(filepath.Join(dir, "block_size_bytes"))
	// Leave the memory unknown where the block size stays unread
	if err != nil {
		return 0
	}
	block, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 16, 64)
	// Leave the memory unknown where the block size reads in another form
	if err != nil {
		return 0
	}
	states, _ := filepath.Glob(filepath.Join(dir, "memory*", "state"))
	var total int64
	// Count every block the kernel holds online
	for _, path := range states {
		state, err := os.ReadFile(path)
		// Count a block that is online
		if err == nil && strings.TrimSpace(string(state)) == "online" {
			total += block
		}
	}
	return total
}

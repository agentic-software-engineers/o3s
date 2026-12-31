package size_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/size"
)

// blocks lays out memory blocks of 128 MiB as the kernel does, each online or offline as named.
func blocks(t *testing.T, states ...string) string {
	t.Helper()
	dir := t.TempDir()
	// Stop when the block size stays unwritten
	if err := os.WriteFile(filepath.Join(dir, "block_size_bytes"), []byte("8000000\n"), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Write every block with its state
	for i, state := range states {
		block := filepath.Join(dir, "memory"+strconv.Itoa(i))
		// Stop when the block stays unwritten
		if err := os.MkdirAll(block, 0o700); err != nil {
			t.Fatalf("Setup: %v", err)
		}
		// Stop when the block's state stays unwritten
		if err := os.WriteFile(filepath.Join(block, "state"), []byte(state+"\n"), 0o600); err != nil {
			t.Fatalf("Setup: %v", err)
		}
	}
	return dir
}

// A home's VM offers the whole memory it was given, every online block of it, beyond what its kernel keeps back.
func TestGuestOffersTheVMsWholeMemory(t *testing.T) {
	states := append(strings.Fields(strings.Repeat("online ", 32)), "offline")

	got := size.GuestIn(blocks(t, states...))

	// Require the 32 online blocks of 128 MiB
	if got.Memory != 4*gib {
		t.Errorf("GuestIn().Memory = %d, want %d", got.Memory, 4*gib)
	}
}

// A cage may take all of a home's VM, the memory the VM was given.
func TestCageTakesTheWholeVM(t *testing.T) {
	vm := size.GuestIn(blocks(t, strings.Fields(strings.Repeat("online ", 32))...))

	got, err := size.Cage(vm, size.Settings{Memory: 4 * gib})

	// Require the limit taken
	if err != nil || got.Memory != 4*gib {
		t.Errorf("Cage() = %+v, %v, want a memory limit of 4 GiB", got, err)
	}
}

// A cage beyond a home's VM is turned away in words that name the VM and the most it offers.
func TestCageBeyondTheVMNamesTheVM(t *testing.T) {
	vm := size.GuestIn(blocks(t, strings.Fields(strings.Repeat("online ", 32))...))

	_, err := size.Cage(vm, size.Settings{Memory: 8 * gib})

	want := "resources.memory asks for 8GiB, where the home's VM offers 4GiB"
	// Require the VM and its memory named
	if err == nil || !strings.HasPrefix(err.Error(), want) {
		t.Errorf("Cage() = %v, want %q", err, want)
	}
}

// A system without memory blocks offers the memory its kernel counts, under the VM's name.
func TestGuestWithoutBlocksOffersTheCountedMemory(t *testing.T) {
	got := size.GuestIn(t.TempDir())

	want := size.Host()
	want.Name = "the home's VM"
	// Require the memory the kernel counts, named as the VM
	if got != want {
		t.Errorf("GuestIn() = %+v, want %+v", got, want)
	}
}

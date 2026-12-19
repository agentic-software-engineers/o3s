package vm_test

import (
	"context"
	"os"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/vm"
	"github.com/agentic-software-engineers/o3s/internal/vmstate"
)

// status is an engine that names one status for every VM.
type status string

// Status names the engine's one status.
func (s status) Status(context.Context, string) (string, error) {
	return string(s), nil
}

// Any engine's status reads as the state a home's VM is in, a VM whose home is unfinished read as unfinished.
func TestStateReadsAnyEnginesStatus(t *testing.T) {
	tests := []struct {
		status string
		marked bool
		want   vmstate.State
	}{
		{"Absent", false, vmstate.Absent},
		{"Running", false, vmstate.Unfinished},
		{"Running", true, vmstate.Running},
		{"Stopped", true, vmstate.Stopped},
	}

	// Read the state for every status, for a finished home and an unfinished one
	for _, tt := range tests {
		t.Setenv("XDG_STATE_HOME", t.TempDir())
		// Mark the home finished where the case asks for it
		if tt.marked {
			_ = os.MkdirAll(paths.Home(fixture.HomeName), 0o700)
			_ = vm.MarkReady(fixture.HomeName)
		}

		got, err := vm.ReadState(t.Context(), status(tt.status), fixture.VMName, fixture.HomeName)

		// Report a state that differs
		if err != nil || got != tt.want {
			t.Errorf("ReadState(%s, marked %v) = %q, %v, want %q", tt.status, tt.marked, got, err, tt.want)
		}
	}
}

// A finished VM marked unfinished reads as unfinished, and marking it again leaves it so.
func TestAnUnfinishedMarkOutlastsTheFinish(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	_ = os.MkdirAll(paths.Home(fixture.HomeName), 0o700)
	_ = vm.MarkReady(fixture.HomeName)

	first := vm.MarkUnfinished(fixture.HomeName)
	again := vm.MarkUnfinished(fixture.HomeName)
	got, err := vm.ReadState(t.Context(), status("Running"), fixture.VMName, fixture.HomeName)

	// Report a mark that fails or a VM that still reads as finished
	if first != nil || again != nil || err != nil || got != vmstate.Unfinished {
		t.Errorf("MarkUnfinished() = %v, then %v, ReadState() = %q, %v, want unfinished", first, again, got, err)
	}
}

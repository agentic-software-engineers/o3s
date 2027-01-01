//go:build unix

package cli

import (
	"strings"
	"testing"

	"github.com/creack/pty"

	"github.com/agentic-software-engineers/o3s/internal/vmstate"
)

// A user who answers No at the terminal keeps the VM running and hears the command that restarts it.
func TestANoAtTheTerminalKeepsTheVMRunning(t *testing.T) {
	ptmx, tty, err := pty.Open()
	// Stop when the terminal fails to open
	if err != nil {
		t.Fatalf("Setup: pty.Open() = %v", err)
	}
	t.Cleanup(func() { _ = ptmx.Close(); _ = tty.Close() })
	// Stop when the answer fails to type
	if _, err := ptmx.WriteString("n\r"); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	steps, out, err := aRestart(t, restartable{status: string(vmstate.Running)}, tty, urgentImage, false, false)

	// Require the question, no step and the command named
	if err != nil || len(steps) > 0 || !strings.Contains(out, "Restart the VM now? [y/N]") || !strings.Contains(out, "o3s update image --restart") {
		t.Errorf("leadOnto() took %v, printed %q, = %v, want the question, no step and the command named", steps, out, err)
	}
}

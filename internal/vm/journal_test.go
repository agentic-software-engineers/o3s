package vm_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// errRefused is how the journal's shell turns a command away.
var errRefused = errors.New("refused")

// journalShell is a VM's shell that prints the command it is given beside the VM's name, and turns away a command that
// holds the refused word.
type journalShell struct {
	refused string
}

// Exec prints the command, its reason on stderr where it turns the command away.
func (s journalShell) Exec(_ context.Context, name string, _ io.Reader, out, errOut io.Writer, args ...string) error {
	// Turn the refused command away
	if s.refused != "" && slices.Contains(args, s.refused) {
		fmt.Fprint(errOut, fixture.Message)
		return errRefused
	}
	_, err := fmt.Fprintf(out, "%s: %s", name, strings.Join(args, " "))
	return err
}

// journalFiles reads the two logs of a folder by their names.
func journalFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	// Read each log
	for _, name := range []string{"journal.log", "kernel.log"} {
		content, err := os.ReadFile(filepath.Join(dir, name))
		// Stop when a log is missing
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		files[name] = string(content)
	}
	return files
}

// The journal and the kernel's log of the VM's current boot each land in a file of their own.
func TestJournalWritesTheGuestsJournalAndKernelLog(t *testing.T) {
	dir := t.TempDir()

	err := vm.Journal(t.Context(), journalShell{}, fixture.VMName, dir)

	want := map[string]string{
		"journal.log": fixture.VMName + ": journalctl --no-pager --boot",
		"kernel.log":  fixture.VMName + ": journalctl --no-pager --dmesg",
	}
	// Require both logs from the named VM
	if diff := cmp.Diff(want, journalFiles(t, dir)); err != nil || diff != "" {
		t.Errorf("Journal() = %v, files (-want +got):\n%s", err, diff)
	}
}

// A log the guest refuses keeps the guest's reason in its file, and the other log is written all the same.
func TestJournalGoesOnPastALogTheGuestRefuses(t *testing.T) {
	dir := t.TempDir()

	err := vm.Journal(t.Context(), journalShell{refused: "--boot"}, fixture.VMName, dir)

	want := map[string]string{
		"journal.log": fixture.Message,
		"kernel.log":  fixture.VMName + ": journalctl --no-pager --dmesg",
	}
	// Require the refusal handed back, its reason kept and the kernel's log written
	if diff := cmp.Diff(want, journalFiles(t, dir)); !errors.Is(err, errRefused) || diff != "" {
		t.Errorf("Journal() = %v, want %v, files (-want +got):\n%s", err, errRefused, diff)
	}
}

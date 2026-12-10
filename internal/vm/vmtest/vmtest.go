// Package vmtest holds a fake of a driver's shell, which runs each command on this machine in place of a VM, and the
// contract that holds it to the drivers.
package vmtest

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os/exec"
	"strconv"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// Local runs each command on this machine in place of the VM, with the given streams.
type Local struct{}

// Exec runs the command on this machine, and hands back its failure.
func (Local) Exec(ctx context.Context, _ string, in io.Reader, out, errOut io.Writer, args ...string) error {
	cmd := exec.CommandContext(ctx, args[0], args[1:]...) //nolint:gosec // the fake runs the commands its tests name
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, errOut
	return cmd.Run()
}

// failCode is the exit code the contract's failing command ends with.
const failCode = 7

// ExecContract checks that a shell runs commands in the named VM the way a driver does: every byte of its input
// reaches the command, every byte the command writes comes back, and a command that fails hands back its exit code.
func ExecContract(t *testing.T, s vm.Shell, name string) {
	t.Helper()
	in := make([]byte, 1<<16)
	// Fill the input with every byte value, over and over
	for i := range in {
		in[i] = byte(i)
	}
	var out, errOut bytes.Buffer

	err := s.Exec(t.Context(), name, bytes.NewReader(in), &out, &errOut, "cat")
	failed := s.Exec(t.Context(), name, nil, io.Discard, io.Discard, "sh", "-c", "exit "+strconv.Itoa(failCode))

	// Require every byte through the command and back
	if err != nil || !bytes.Equal(out.Bytes(), in) {
		t.Errorf("Exec(cat) = %v, %d bytes back of %d, stderr %q, want them all", err, out.Len(), len(in), errOut.String())
	}
	exit, ok := errors.AsType[*exec.ExitError](failed)
	// Require the failing command's exit code
	if !ok || exit.ExitCode() != failCode {
		t.Errorf("Exec(exit %d) = %v, want an exit error with its code", failCode, failed)
	}
}

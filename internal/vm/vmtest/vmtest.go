// Package vmtest holds a fake of a driver's shell, which runs each command on this machine in place of a VM, and the
// contracts that hold fakes to the drivers.
package vmtest

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os/exec"
	"strconv"
	"strings"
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

// DriverContract checks that a driver takes a VM through its life the way every driver does: an absent VM refuses a
// start and takes a delete, Create leaves it stopped, a stopped VM refuses commands, Start runs it and its commands,
// Stop stops it, and Delete leaves it absent.
func DriverContract(t *testing.T, d vm.Driver, m vm.Machine) {
	t.Helper()
	ctx := t.Context()
	// state requires the VM to stand where the step leaves it
	state := func(step, want string) {
		t.Helper()
		got, err := d.Status(ctx, m.Name)
		// Name the state that differs
		if err != nil || !strings.EqualFold(got, want) {
			t.Fatalf("Status() after %s = %q, %v, want %s", step, got, err, want)
		}
	}
	run := func() error { return d.Exec(ctx, m.Name, nil, io.Discard, io.Discard, "true") }

	state("nothing", "Absent")
	// Require an absent VM to refuse a start
	if err := d.Start(ctx, m.Name); !errors.Is(err, vm.ErrAbsent) {
		t.Fatalf("Start() on an absent VM = %v, want ErrAbsent", err)
	}
	// Require an absent VM to take a delete
	if err := d.Delete(ctx, m.Name); err != nil {
		t.Fatalf("Delete() on an absent VM = %v, want nil", err)
	}
	// Require a made VM
	if err := d.Create(ctx, m); err != nil {
		t.Fatalf("Create() = %v", err)
	}
	state("Create", "Stopped")
	// Require a stopped VM to refuse commands
	if err := run(); err == nil {
		t.Errorf("Exec() on a stopped VM = nil, want a failure")
	}
	// Require a running VM
	if err := d.Start(ctx, m.Name); err != nil {
		t.Fatalf("Start() = %v", err)
	}
	state("Start", "Running")
	// Require a running VM to run commands
	if err := run(); err != nil {
		t.Errorf("Exec() on a running VM = %v, want nil", err)
	}
	// Require a stopped VM
	if err := d.Stop(ctx, m.Name); err != nil {
		t.Fatalf("Stop() = %v", err)
	}
	state("Stop", "Stopped")
	// Require the VM gone
	if err := d.Delete(ctx, m.Name); err != nil {
		t.Fatalf("Delete() = %v", err)
	}
	state("Delete", "Absent")
}

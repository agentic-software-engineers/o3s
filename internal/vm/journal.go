package vm

import (
	"context"
	"errors"
	"os"
	"path/filepath"
)

// journals names the files the guest's journal goes to, each by the command that reads it in the VM: every record of the
// VM's current boot, and the kernel's alone, an AppArmor or seccomp denial among them.
var journals = []struct {
	file    string
	command []string
}{
	{"journal.log", []string{"journalctl", "--no-pager", "--boot"}},
	{"kernel.log", []string{"journalctl", "--no-pager", "--dmesg"}},
}

// Journal writes the journal and the kernel's log of a running VM's current boot into the folder, each in a file of its
// own, what its command says on stderr included. A file that fails leaves the other to go on.
func Journal(ctx context.Context, s Shell, name, dir string) error {
	var errs []error
	// Write each log in turn
	for _, j := range journals {
		errs = append(errs, record(ctx, s, name, filepath.Join(dir, j.file), j.command))
	}
	return errors.Join(errs...)
}

// record runs a command in a VM with what it prints, on stdout and stderr alike, in a file.
func record(ctx context.Context, s Shell, name, path string, command []string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	// Hand back a file that fails to open
	if err != nil {
		return err
	}
	return errors.Join(s.Exec(ctx, name, nil, f, f, command...), f.Close())
}

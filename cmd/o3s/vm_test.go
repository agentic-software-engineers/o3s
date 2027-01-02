package main

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/need"
	"github.com/agentic-software-engineers/o3s/internal/vm"
	"github.com/agentic-software-engineers/o3s/internal/vm/vmtest"
)

// scriptVM is a driver that keeps each VM as a file in the script's work folder, so a script sees each VM o3s makes,
// starts, runs commands in, stops and deletes. It lists the commands it runs in $WORK/vm.log, hands the commands for
// the guest's o3s their answers, runs every other command on this machine, and fails as the files a script leaves in
// $WORK ask: no-engine for the check, vm-fails for a start, vm-rolls-back for a new image's start, stage-fails for a
// stage, guest-fails for the guest's init, with the message the file holds.
type scriptVM struct {
	vm.Native
}

// The scripted driver takes a VM through its life the way the real drivers do, so the scripts assert what holds for
// them.
func TestTheScriptedDriverKeepsTheDriverContract(t *testing.T) {
	t.Setenv("WORK", t.TempDir())
	vmtest.DriverContract(t, scriptVM{}, vm.Machine{Name: fixture.VMName, CPUs: fixture.VMCPUs, Memory: fixture.VMMemory, Disk: fixture.VMDisk})
}

// work is the script's work folder.
func (scriptVM) work() string {
	return os.Getenv("WORK")
}

// state is the file that holds where the VM stands.
func (s scriptVM) state(name string) string {
	return filepath.Join(s.work(), "vms", name)
}

// Status reads where the VM stands, Absent for one the script lacks.
func (s scriptVM) Status(_ context.Context, name string) (string, error) {
	b, err := os.ReadFile(s.state(name))
	// Read a VM the script lacks as absent
	if errors.Is(err, fs.ErrNotExist) {
		return "Absent", nil
	}
	return strings.TrimSpace(string(b)), err
}

// set records where the VM stands.
func (s scriptVM) set(name, status string) error {
	// Hand back a folder for the VMs that fails to appear
	if err := os.MkdirAll(filepath.Dir(s.state(name)), 0o750); err != nil {
		return err
	}
	return os.WriteFile(s.state(name), []byte(status+"\n"), 0o600)
}

// log lists a step in $WORK/vm.log.
func (s scriptVM) log(words ...string) error {
	f, err := os.OpenFile(filepath.Join(s.work(), "vm.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	// Hand back a log that fails to open
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(f, strings.Join(words, " "))
	return errors.Join(err, f.Close())
}

// errHostServes marks a VM deleted while the home's host process still serves sockets in its folder.
var errHostServes = errors.New("the home's host process still serves sockets in the VM's folder")

// errNoEngine marks a machine the script takes the VM's engine away from.
var errNoEngine = errors.New("this machine lacks what runs the home's VM")

// Needs misses the engine where the script takes it away.
func (s scriptVM) Needs() []need.Need {
	// Name the missing engine the script asks for
	if _, err := os.Stat(filepath.Join(s.work(), "no-engine")); err == nil {
		return []need.Need{{Name: "engine", Says: "fix: install the engine", Err: errNoEngine}}
	}
	return []need.Need{{Name: "engine", Met: true, Says: "engine ready"}}
}

// Create records a stopped VM with the machine's sizes.
func (s scriptVM) Create(_ context.Context, m vm.Machine) error {
	// Hand back a step that stays unlisted
	if err := s.log("create", m.Name, fmt.Sprint(m.CPUs), fmt.Sprint(m.Memory), fmt.Sprint(m.Disk)); err != nil {
		return err
	}
	status, _ := s.Status(context.Background(), m.Name)
	// Keep a VM that stands as it stands
	if status != "Absent" {
		return nil
	}
	return s.set(m.Name, "Stopped")
}

// Start records a running VM, and fails with the message $WORK/vm-fails holds.
func (s scriptVM) Start(_ context.Context, name string) error {
	// Hand back a step that stays unlisted
	if err := s.log("start", name); err != nil {
		return err
	}
	// Fail with the message the script asks for
	if b, err := os.ReadFile(filepath.Join(s.work(), "vm-fails")); err == nil {
		return errors.New(strings.TrimSpace(string(b)))
	}
	status, _ := s.Status(context.Background(), name)
	// Turn away a VM that is yet to be made
	if status == "Absent" {
		return vm.ErrAbsent
	}
	// Boot the staged disk, which leaves no image waiting
	if err := os.Remove(s.staged(name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	// Run the earlier image where the script has the new one fail, with the message the file holds
	if b, err := os.ReadFile(filepath.Join(s.work(), "vm-rolls-back")); err == nil {
		return errors.Join(s.set(name, "Running"), fmt.Errorf("%w: %s", vm.ErrRolledBack, strings.TrimSpace(string(b))))
	}
	return s.set(name, "Running")
}

// NewImage finds a new image where the script leaves $WORK/new-image, and turns it away where the script leaves
// $WORK/image-rejected.
func (s scriptVM) NewImage(context.Context, string) (bool, error) {
	// Turn away the image the script marks as failed
	if _, err := os.Stat(filepath.Join(s.work(), "image-rejected")); err == nil {
		return false, vm.ErrRejected
	}
	_, err := os.Stat(filepath.Join(s.work(), "new-image"))
	return err == nil, nil
}

// staged is the file that stands for the root disk staged for the VM's next start.
func (s scriptVM) staged(name string) string {
	return filepath.Join(s.work(), "staged-"+name)
}

// Stage lists the stage and takes the new image in as the VM's staged disk, and fails with the message $WORK/stage-fails
// holds.
func (s scriptVM) Stage(_ context.Context, name string) (bool, error) {
	// Fail with the message the script asks for
	if b, err := os.ReadFile(filepath.Join(s.work(), "stage-fails")); err == nil {
		return false, errors.New(strings.TrimSpace(string(b)))
	}
	return true, errors.Join(s.log("stage", name), os.Rename(filepath.Join(s.work(), "new-image"), s.staged(name)))
}

// Waiting reads when the VM's staged disk was staged and the urgent fix its text names, nothing where none waits.
func (s scriptVM) Waiting(_ context.Context, name string) (vm.Waiting, error) {
	info, err := os.Stat(s.staged(name))
	// Report a VM without a staged disk as one where none waits
	if errors.Is(err, fs.ErrNotExist) {
		return vm.Waiting{}, nil
	}
	// Hand back a staged disk that fails to read
	if err != nil {
		return vm.Waiting{}, err
	}
	fix, err := os.ReadFile(s.staged(name))
	return vm.Waiting{Since: info.ModTime(), Urgent: strings.TrimSpace(string(fix))}, err
}

// CheckUrgent finds the fix the VM's record names already.
func (s scriptVM) CheckUrgent(ctx context.Context, name string) (vm.Waiting, error) {
	return s.Waiting(ctx, name)
}

// Stop records a stopped VM.
func (s scriptVM) Stop(_ context.Context, name string) error {
	return errors.Join(s.log("stop", name), s.set(name, "Stopped"))
}

// Delete forgets the VM, and fails while the home's host process the systemctl fake runs still serves it.
func (s scriptVM) Delete(_ context.Context, name string) error {
	// Fail as a real VM's folder does while the home's host process still serves sockets in it
	if _, err := os.Stat(filepath.Join(s.work(), "o3s-host-"+name+".service.pid")); err == nil {
		return errors.Join(s.log("delete", name), errHostServes)
	}
	err := os.Remove(s.state(name))
	// Leave a VM the script lacks as it is
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return errors.Join(s.log("delete", name), err)
}

// Exec runs a command in a running VM: it takes in what a push hands the guest's o3s, hands over the logs
// $WORK/guest-logs holds as the guest's o3s collects them, leaves every other command for the guest's o3s to the log,
// and runs any other command on this machine.
func (s scriptVM) Exec(ctx context.Context, name string, in io.Reader, out, errOut io.Writer, args ...string) error {
	status, err := s.Status(ctx, name)
	// Turn away a VM that stays down
	if err != nil || status != "Running" {
		return errors.Join(err, fmt.Errorf("the VM %s is %s", name, status))
	}
	// Hand back a step that stays unlisted
	if err := s.log(append([]string{"exec", name}, args...)...); err != nil {
		return err
	}
	// Open the guest's login shell, which the script leaves at that
	if len(args) == 0 {
		return nil
	}
	words := args[1:]
	// Read past the home the guest's o3s works on
	if len(words) > 1 && words[0] == "--home" {
		words = words[2:]
	}
	command := strings.Join(words, " ")
	// Run a host command itself and stand in for the guest's o3s on the rest
	switch {
	case args[0] != vm.GuestO3S:
		c := exec.CommandContext(ctx, args[0], args[1:]...) //nolint:gosec // the scripts name the commands they run
		c.Stdin, c.Stdout, c.Stderr = in, out, errOut
		return c.Run()
	case strings.HasPrefix(command, "home receive "):
		f, err := os.Create(filepath.Join(s.work(), "pushed.tar"))
		// Hand back a copy of the push that fails to open
		if err != nil {
			return err
		}
		_, err = io.Copy(f, in)
		return errors.Join(err, f.Close())
	case command == "cage logs -":
		return guestLogs(filepath.Join(s.work(), "guest-logs"), out)
	case command == "init":
		return s.guestInit(ctx, errOut)
	case strings.HasPrefix(command, "cage exec -- "):
		return s.guestCageFile(ctx, words[3:], in, out)
	case command == "cage ssh-pair":
		return guestPair(filepath.Join(s.work(), "vm-paired"), in, out)
	case command == "cage ssh-authorize":
		return guestAuthorize(filepath.Join(s.work(), "vm-authorized"), in, out)
	case command == "cage ssh-authorize --remove":
		return os.RemoveAll(filepath.Join(s.work(), "vm-authorized"))
	}
	return nil
}

// guestPair stands in for the guest's cage taking the login key: it keeps the key it reads in the given file and
// answers with the cage's host key.
func guestPair(file string, in io.Reader, out io.Writer) error {
	key, err := io.ReadAll(in)
	// Hand back a key that fails to arrive
	if err != nil {
		return err
	}
	// Hand back a key that stays unkept
	if err := os.WriteFile(file, key, 0o600); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, fixture.PublicKey)
	return err
}

// guestAuthorize stands in for the guest's o3s letting its cage accept a key the user adds: it keeps the key it reads
// in the given file and answers with the line that pins the cage's host key.
func guestAuthorize(file string, in io.Reader, out io.Writer) error {
	key, err := io.ReadAll(in)
	// Hand back a key that fails to arrive
	if err != nil {
		return err
	}
	// Hand back a key that stays unkept
	if err := os.WriteFile(file, key, 0o600); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, "o3s.cage "+fixture.PublicKey)
	return err
}

// guestCageFile stands in for the files of the guest's cage below $WORK/vmcage: a look whether a file exists, a read
// and a write from stdin. It leaves every other command in the cage to the log.
func (s scriptVM) guestCageFile(ctx context.Context, line []string, in io.Reader, out io.Writer) error {
	// Leave a command without a path to the log
	if len(line) < 2 {
		return nil
	}
	file := filepath.Join(s.work(), "vmcage", filepath.FromSlash(line[len(line)-1]))
	// Answer each file command the way the cage's own tools do
	switch line[0] {
	case "test":
		// Fail with test's own exit code where the file is missing
		if _, err := os.Stat(file); err != nil {
			return exec.CommandContext(ctx, "sh", "-c", "exit 1").Run()
		}
	case "cat":
		b, err := os.ReadFile(file)
		// Hand back a file that fails to read
		if err != nil {
			return err
		}
		_, err = out.Write(b)
		return err
	case "install":
		// Hand back a folder that fails to appear
		if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
			return err
		}
		b, err := io.ReadAll(in)
		// Hand back stdin that fails to read
		if err != nil {
			return err
		}
		return os.WriteFile(file, b, 0o600)
	}
	return nil
}

// guestFails is the command that ends a guest's init the script fails, with the exit code it hands on.
const guestFails = "exit 3"

// guestInit readies the stack in the guest, and fails through guestFails with the message $WORK/guest-fails holds.
func (s scriptVM) guestInit(ctx context.Context, errOut io.Writer) error {
	b, err := os.ReadFile(filepath.Join(s.work(), "guest-fails"))
	// Ready the stack where the script lets it
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	// Hand back a failure that stays unread
	if err != nil {
		return err
	}
	fmt.Fprintln(errOut, strings.TrimSpace(string(b)))
	return exec.CommandContext(ctx, "sh", "-c", guestFails).Run()
}

// guestLogs writes the files a folder holds as a tar archive, an empty one where the folder is absent.
func guestLogs(dir string, out io.Writer) error {
	tw := tar.NewWriter(out)
	entries, err := os.ReadDir(dir)
	// Write an empty archive where the folder is absent
	if errors.Is(err, fs.ErrNotExist) {
		return tw.Close()
	}
	// Hand back a folder that fails to read
	if err != nil {
		return err
	}
	// Write every file the folder holds
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		// Hand back a file that fails to read
		if err != nil {
			return err
		}
		// Hand back a header that stays unwritten
		if err := tw.WriteHeader(&tar.Header{Name: e.Name(), Mode: 0o600, Size: int64(len(b))}); err != nil {
			return err
		}
		// Hand back a file that stays unwritten
		if _, err := tw.Write(b); err != nil {
			return err
		}
	}
	return tw.Close()
}

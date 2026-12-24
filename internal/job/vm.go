package job

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"sync"

	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// shareName is how many bytes of a folder's hash name its place among the VM's shares.
const shareName = 8

// Machine is the driver of the VM a home's jobs run in, as far as its jobs reach it: its shell and its vsock device.
type Machine interface {
	// Exec runs a command in the VM with the given streams, and hands back the command's failure.
	Exec(ctx context.Context, name string, in io.Reader, out, errOut io.Writer, args ...string) error
	// Vsock is the host side of the VM's vsock device, on which the host serves each port.
	Vsock(name string) relay.VsockHost
}

// VM is the transport of a home in a VM: its jobs run on the VM's Docker through the VM's shell, build and share
// through the o3s in the VM, and reach the proxy and DNS on the host over vsock ports of their own, which a forward in
// the VM offers as sockets. Only what a job's container sees crosses into the VM, and its keys stay on the host.
type VM struct {
	// Machine is the driver that runs the VM.
	Machine Machine
	// Name names the VM.
	Name string
	// O3S is the o3s in the VM, the one the VM's image installs where empty.
	O3S string
}

// Docker runs the docker CLI in the VM with the arguments and streams given, and hands back its failure as it is, so
// the caller reads its exit code.
func (v VM) Docker(ctx context.Context, args []string, in io.Reader, out, errOut io.Writer) error {
	return v.Machine.Exec(ctx, v.Name, in, out, errOut, append([]string{"docker"}, args...)...)
}

// Build hands the image's files to the o3s in the VM, which builds the image from them with the devcontainer CLI on
// the VM's Docker, its log going to the writer.
func (v VM) Build(ctx context.Context, image Image, log io.Writer) error {
	return v.stream(ctx, func(w io.Writer) error { return Pack(w, image.Files) }, log, log, v.guest("build", image.Tag))
}

// Share carries the folder's files to the o3s in the VM, which lays them out in a place of the folder's own among the
// VM's shares in place of what it held before, and hands back where they lie in the VM.
func (v VM) Share(ctx context.Context, dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	// Hand back a folder whose place stays unknown
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(abs))
	name := hex.EncodeToString(sum[:shareName])
	var errOut bytes.Buffer
	err = v.stream(ctx, func(w io.Writer) error { return PackFolder(w, abs) }, io.Discard, &errOut, v.guest("share", name))
	// Name a share that fails, in the guest's own words
	if err != nil {
		return "", fmt.Errorf("share %s into the VM %s: %w: %s", dir, v.Name, err, bytes.TrimSpace(errOut.Bytes()))
	}
	return path.Join(paths.GuestJobShares, name), nil
}

// Listen serves the proxy and DNS on the job's vsock services of the VM, which the VM's forward offers as proxy.sock
// and dns.sock in the job's folder there, until the stop it hands back closes them. The VM serves one job at a time,
// so a second job's Listen fails while the first one's services listen.
func (v VM) Listen(ctx context.Context, proxy, dns relay.Handler) (string, func() error, error) {
	r := relay.New(v.Machine.Vsock(v.Name))
	_ = r.Handle(relay.JobProxy, proxy)
	_ = r.Handle(relay.JobDNS, dns)
	ctx, cancel := context.WithCancel(ctx)
	served := make(chan error, 1)
	go func() { served <- r.Serve(ctx) }()
	// Go on once both services listen, or hand back the service that fails to
	select {
	case <-r.Listening():
	case err := <-served:
		cancel()
		return "", nil, err
	}
	stop := sync.OnceValue(func() error {
		cancel()
		return <-served
	})
	return paths.GuestJobSockets, stop, nil
}

// guest is the command line of the o3s in the VM for one of its job steps.
func (v VM) guest(step, arg string) []string {
	o3s := v.O3S
	// Run the o3s the VM's image installs where none is named
	if o3s == "" {
		o3s = vm.GuestO3S
	}
	return []string{o3s, "host", "job", step, arg}
}

// stream runs a command in the VM with what the writer writes as its input, and hands back the command's failure
// together with the writer's.
func (v VM) stream(ctx context.Context, write func(io.Writer) error, out, errOut io.Writer, args []string) error {
	pr, pw := io.Pipe()
	written := make(chan error, 1)
	go func() {
		err := write(pw)
		pw.CloseWithError(err)
		written <- err
	}()
	err := v.Machine.Exec(ctx, v.Name, pr, out, errOut, args...)
	_ = pr.CloseWithError(io.ErrClosedPipe)
	wrote := <-written
	// Leave out the closed pipe of a command that ended before its input did, whose own failure tells why
	if errors.Is(wrote, io.ErrClosedPipe) {
		wrote = nil
	}
	return errors.Join(wrote, err)
}

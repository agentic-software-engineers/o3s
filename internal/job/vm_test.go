//go:build unix

package job_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"path"
	"strings"
	"sync"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/job"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// machine stands in for a VM's driver: it records each command with the VM it names and the input it takes, answers
// with its reply, and serves the VM's vsock ports beside its socket.
type machine struct {
	mu     sync.Mutex
	name   string
	args   []string
	in     []byte
	reply  string
	fail   error
	socket string
}

// Exec records the command and its input, and answers with the reply or the failure.
func (m *machine) Exec(_ context.Context, name string, in io.Reader, out, _ io.Writer, args ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.name, m.args = name, args
	// Take in the whole input where the command has one
	if in != nil {
		m.in, _ = io.ReadAll(in)
	}
	_, _ = io.WriteString(out, m.reply)
	return m.fail
}

// Vsock is the host side of the stand-in's vsock device.
func (m *machine) Vsock(string) relay.VsockHost {
	return relay.VsockHost{Socket: m.socket}
}

// A VM's Docker runs the docker CLI in the VM with the arguments and streams given.
func TestVMRunsDockerInTheVM(t *testing.T) {
	m := &machine{reply: fixture.Reply}
	v := job.VM{Machine: m, Name: fixture.VMName}
	var out bytes.Buffer

	err := v.Docker(t.Context(), []string{"image", "inspect", fixture.Job}, strings.NewReader(fixture.Message), &out, io.Discard)

	// Require the docker CLI in the named VM, with the input taken and the output back
	if err != nil || m.name != fixture.VMName || strings.Join(m.args, " ") != "docker image inspect "+fixture.Job || string(m.in) != fixture.Message || out.String() != fixture.Reply {
		t.Errorf("Docker = %v, ran %q in %s with %q, out %q", err, m.args, m.name, m.in, out.String())
	}
}

// A docker command that fails in the VM hands back its failure as it is, so the caller reads its exit code.
func TestVMHandsBackDockersFailure(t *testing.T) {
	failed := errors.New(fixture.Reply)
	v := job.VM{Machine: &machine{fail: failed}, Name: fixture.VMName}

	err := v.Docker(t.Context(), []string{"version"}, nil, io.Discard, io.Discard)

	// Require the failure itself
	if !errors.Is(err, failed) {
		t.Errorf("Docker = %v, want %v", err, failed)
	}
}

// A VM builds a job's image through the guest's o3s, which takes the image's files on its input and builds them under
// the image's tag, its log coming back.
func TestVMBuildsTheImageThroughTheGuest(t *testing.T) {
	m := &machine{reply: fixture.Reply}
	v := job.VM{Machine: m, Name: fixture.VMName}
	img := job.Image{Tag: fixture.Job, Files: map[string][]byte{fixture.PlanFile: []byte(fixture.PlanStep)}}
	var log bytes.Buffer

	err := v.Build(t.Context(), img, &log)

	got, readErr := job.ReadImage(bytes.NewReader(m.in), fixture.Job)
	want := strings.Join([]string{vm.GuestO3S, "host", "job", "build", fixture.Job}, " ")
	// Require the guest's build under the tag, with the image's files and the log back
	if err != nil || strings.Join(m.args, " ") != want || readErr != nil || string(got.Files[fixture.PlanFile]) != fixture.PlanStep || log.String() != fixture.Reply {
		t.Errorf("Build = %v, ran %q, files %v (%v), log %q, want %q", err, m.args, got.Files, readErr, log.String(), want)
	}
}

// A VM runs the o3s its fields name in the guest, in place of the one the image installs.
func TestVMRunsTheGuestsO3sItNames(t *testing.T) {
	m := &machine{}
	v := job.VM{Machine: m, Name: fixture.VMName, O3S: fixture.Binary + "-test"}

	_ = v.Build(t.Context(), job.Image{Tag: fixture.Job}, io.Discard)

	// Require the named o3s
	if len(m.args) == 0 || m.args[0] != fixture.Binary+"-test" {
		t.Errorf("Build ran %q, want %s first", m.args, fixture.Binary+"-test")
	}
}

// A VM shares a folder of the host by carrying its files to the guest's o3s, which lays them out in the folder of job
// shares, and hands back where they lie in the VM.
func TestVMSharesAFolderIntoTheVM(t *testing.T) {
	src := t.TempDir()
	var packed bytes.Buffer
	// Stop when the folder's file fails to appear
	if err := errors.Join(job.Pack(&packed, map[string][]byte{fixture.PlanFile: []byte(fixture.PlanStep)}), job.Unpack(&packed, src)); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	m := &machine{}
	v := job.VM{Machine: m, Name: fixture.VMName}

	dir, err := v.Share(t.Context(), src)

	got := t.TempDir()
	unpackErr := job.Unpack(bytes.NewReader(m.in), got)
	name := path.Base(dir)
	want := strings.Join([]string{vm.GuestO3S, "host", "job", "share", name}, " ")
	// Require the folder of job shares in the VM, the guest's share under its name, and the folder's file carried
	if err != nil || path.Dir(dir) != paths.GuestJobShares || strings.Join(m.args, " ") != want || unpackErr != nil || read(t, got, fixture.PlanFile) != fixture.PlanStep {
		t.Errorf("Share = %q, %v, ran %q, carried %v, want %s below %s", dir, err, m.args, unpackErr, want, paths.GuestJobShares)
	}
}

// Each folder of the host keeps one place of its own in the VM, so sharing it again replaces it and another folder
// stays apart.
func TestVMGivesEachFolderItsOwnPlace(t *testing.T) {
	one, other := t.TempDir(), t.TempDir()
	v := job.VM{Machine: &machine{}, Name: fixture.VMName}

	first, err1 := v.Share(t.Context(), one)
	again, err2 := v.Share(t.Context(), one)
	apart, err3 := v.Share(t.Context(), other)

	// Require one place for the same folder and another for the other
	if err := errors.Join(err1, err2, err3); err != nil || first != again || first == apart {
		t.Errorf("Share = %q, %q, %q, %v, want the first two alike and the third apart", first, again, apart, err)
	}
}

// A share the guest refuses names the guest's own words.
func TestVMNamesAShareTheGuestRefuses(t *testing.T) {
	v := job.VM{Machine: &machine{fail: errors.New(fixture.Reply)}, Name: fixture.VMName}

	_, err := v.Share(t.Context(), t.TempDir())

	// Require the failure
	if err == nil || !strings.Contains(err.Error(), fixture.Reply) {
		t.Errorf("Share = %v, want the guest's failure", err)
	}
}

// A VM offers a job's proxy and DNS on the job's vsock services, each to its own handler, and hands back the folder
// in the VM where the guest's forward offers them as proxy.sock and dns.sock.
func TestVMOffersTheJobsServicesOverVsock(t *testing.T) {
	m := &machine{socket: path.Join(sockettest.Dir(t), "vm.vsock")}
	v := job.VM{Machine: m, Name: fixture.VMName}
	answer := func(word string) relay.Handler {
		return func(_ context.Context, c net.Conn) { _, _ = c.Write([]byte(word)) }
	}

	dir, stop, err := v.Listen(t.Context(), answer("proxy"), answer("dns"))

	// Stop when the services fail to listen
	if err != nil {
		t.Fatalf("Listen = %v", err)
	}
	defer func() { _ = stop() }()
	// Require the folder the guest's forward offers
	if dir != paths.GuestJobSockets {
		t.Errorf("Listen = %q, want %s", dir, paths.GuestJobSockets)
	}
	// Require each service to reach its own handler
	for s, want := range map[relay.Service]string{relay.JobProxy: "proxy", relay.JobDNS: "dns"} {
		c, err := m.Vsock(fixture.VMName).Dial(t.Context(), s)
		// Name a service that fails to answer
		if err != nil {
			t.Errorf("dial %s = %v", s, err)
			continue
		}
		got, _ := io.ReadAll(c)
		_ = c.Close()
		// Name a service that reaches another handler
		if string(got) != want {
			t.Errorf("%s answered %q, want %q", s, got, want)
		}
	}
}

// Stopping a job's services closes them, so the VM reaches them no more.
func TestVMStopsTheJobsServices(t *testing.T) {
	m := &machine{socket: path.Join(sockettest.Dir(t), "vm.vsock")}
	v := job.VM{Machine: m, Name: fixture.VMName}
	_, stop, err := v.Listen(t.Context(), func(context.Context, net.Conn) {}, func(context.Context, net.Conn) {})
	// Stop when the services fail to listen
	if err != nil {
		t.Fatalf("Setup: Listen = %v", err)
	}

	err = stop()

	_, dialErr := m.Vsock(fixture.VMName).Dial(t.Context(), relay.JobProxy)
	// Require a clean stop and a service out of reach
	if err != nil || dialErr == nil {
		t.Errorf("stop = %v, dial after = %v, want nil and a refusal", err, dialErr)
	}
}

// A second job of the same VM waits its turn, since the VM's job services serve one job at a time.
func TestVMServesOneJobAtATime(t *testing.T) {
	m := &machine{socket: path.Join(sockettest.Dir(t), "vm.vsock")}
	v := job.VM{Machine: m, Name: fixture.VMName}
	idle := func(context.Context, net.Conn) {}
	_, stop, err := v.Listen(t.Context(), idle, idle)
	// Stop when the first job's services fail to listen
	if err != nil {
		t.Fatalf("Setup: Listen = %v", err)
	}
	defer func() { _ = stop() }()

	_, _, err = v.Listen(t.Context(), idle, idle)

	// Require the second job turned away while the first one's services listen
	if !errors.Is(err, relay.ErrSocketInUse) {
		t.Errorf("second Listen = %v, want ErrSocketInUse", err)
	}
}

//go:build integration && linux

package vm_test

import (
	"bytes"
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/job"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/release"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// hostJobRunsOnTheVMsDocker checks that a VM home's host job runs on the VM's Docker: a folder of the host lands
// read-only in a job's container, and the job's sockets in the VM reach the handlers on the host over the job's vsock
// services.
func hostJobRunsOnTheVMsDocker(t *testing.T, d vm.Driver, name string) {
	t.Helper()
	v := job.VM{Machine: d, Name: name, O3S: guestO3s}

	t.Run("a shared folder reaches a job's container read-only", func(t *testing.T) {
		src := t.TempDir()
		// Stop when the folder's file fails to appear
		if err := os.WriteFile(filepath.Join(src, filepath.Base(fixture.PlanFile)), []byte(fixture.PlanStep), 0o644); err != nil {
			t.Fatalf("Setup: %v", err)
		}
		ref, err := guest(t, d, name, "sh", "-c", "grep -m1 -F '"+release.CageImage+":' /usr/lib/o3s/images.ref | sed 's/@.*//'")
		// Stop when the VM holds no cage image to run
		if err != nil || strings.TrimSpace(ref) == "" {
			t.Fatalf("Setup: the VM's cage image = %q, %v", ref, err)
		}

		dir, shareErr := v.Share(t.Context(), src)
		var out, errOut bytes.Buffer
		runErr := v.Docker(t.Context(), []string{"run", "--rm", "--entrypoint", "sh", "-v", dir + ":/share:ro", strings.TrimSpace(ref), "-c", "cat /share/" + filepath.Base(fixture.PlanFile) + " && ! touch /share/new 2>/dev/null"}, nil, &out, &errOut)

		// Require the folder's file in the container, which the container may not write
		if shareErr != nil || runErr != nil || out.String() != fixture.PlanStep {
			t.Errorf("Share = %q, %v, docker run = %v, out %q, err %q, want %q", dir, shareErr, runErr, out.String(), errOut.String(), fixture.PlanStep)
		}
	})

	t.Run("a job's proxy socket in the VM reaches its handler on the host", func(t *testing.T) {
		dir, stop, err := v.Listen(t.Context(), func(_ context.Context, c net.Conn) { _, _ = c.Write([]byte(fixture.Reply)) }, func(context.Context, net.Conn) {})
		// Stop when the job's services fail to listen
		if err != nil {
			t.Fatalf("Listen = %v", err)
		}
		defer func() { _ = stop() }()

		got, err := guest(t, d, name, "socat", "-u", "UNIX-CONNECT:"+dir+"/proxy.sock", "-")

		// Require the handler's answer in the VM, in the folder the transport names
		if err != nil || dir != paths.GuestJobSockets || got != fixture.Reply {
			t.Errorf("proxy.sock in %s answered %q, %v, want %q", dir, got, err, fixture.Reply)
		}
	})
}

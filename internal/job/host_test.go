//go:build unix

package job_test

import (
	"bytes"
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/job"
)

// fakeCLI writes a script that records its arguments and the folder it runs in to a file, and prints what it is given.
func fakeCLI(t *testing.T, say string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	record := filepath.Join(dir, "args")
	cli := filepath.Join(dir, "cli")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + record + "\ncat\nprintf '" + say + "'\n"
	// Stop when the script stays unwritten
	if err := os.WriteFile(cli, []byte(script), 0o755); err != nil { //nolint:gosec // the test runs its own script
		t.Fatalf("Setup: WriteFile = %v", err)
	}
	return cli, record
}

// recorded reads the arguments a fake CLI recorded, one per line.
func recorded(t *testing.T, record string) []string {
	t.Helper()
	data, err := os.ReadFile(record)
	// Stop when the CLI recorded nothing
	if err != nil {
		t.Fatalf("the CLI recorded nothing: %v", err)
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

// The host's Docker runs the docker CLI with the arguments and streams given.
func TestHostRunsTheDockerCLIWithItsStreams(t *testing.T) {
	cli, record := fakeCLI(t, fixture.Job)
	h := job.Host{DockerCLI: cli}
	var out bytes.Buffer

	err := h.Docker(t.Context(), []string{"image", "inspect", fixture.Job}, strings.NewReader(fixture.PlanStep), &out, io.Discard)

	// Require the CLI to take the arguments and the input, and its output to come back
	if got := recorded(t, record); err != nil || strings.Join(got, " ") != "image inspect "+fixture.Job || out.String() != fixture.PlanStep+fixture.Job {
		t.Errorf("Docker = %v, args %q, out %q, want nil, image inspect %s, %q", err, got, out.String(), fixture.Job, fixture.PlanStep+fixture.Job)
	}
}

// The host builds an image with the devcontainer CLI from a folder that holds the image's files, tagged as asked.
func TestHostBuildsTheImageFromItsFiles(t *testing.T) {
	dir := t.TempDir()
	record := filepath.Join(dir, "args")
	cli := filepath.Join(dir, "devcontainer")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + record + "\nwhile [ \"$1\" != --workspace-folder ]; do shift; done\ncp \"$2/.devcontainer/Dockerfile\" " + dir + "/seen\n"
	// Stop when the script stays unwritten
	if err := os.WriteFile(cli, []byte(script), 0o755); err != nil { //nolint:gosec // the test runs its own script
		t.Fatalf("Setup: WriteFile = %v", err)
	}
	h := job.Host{DevcontainerCLI: cli}
	img := job.Image{Tag: fixture.Job, Files: map[string][]byte{".devcontainer/Dockerfile": []byte(fixture.PlanStep)}}

	err := h.Build(t.Context(), img, io.Discard)

	seen, _ := os.ReadFile(filepath.Join(dir, "seen"))
	args := strings.Join(recorded(t, record), " ")
	// Require a build of the files under the tag
	if err != nil || !strings.HasPrefix(args, "build ") || !strings.Contains(args, "--image-name "+fixture.Job) || string(seen) != fixture.PlanStep {
		t.Errorf("Build = %v, args %q, Dockerfile %q, want a build tagged %s from %q", err, args, seen, fixture.Job, fixture.PlanStep)
	}
}

// The host offers a job's proxy and DNS as proxy.sock and dns.sock in a folder of their own, each to its handler.
func TestHostOffersTheProxyAndDNSAsSockets(t *testing.T) {
	h := job.Host{Sockets: shortTemp(t)}
	answer := func(word string) func(context.Context, net.Conn) {
		return func(_ context.Context, c net.Conn) { _, _ = c.Write([]byte(word)) }
	}

	dir, stop, err := h.Listen(t.Context(), answer("proxy"), answer("dns"))

	// Stop when the sockets fail to open
	if err != nil {
		t.Fatalf("Listen = %v", err)
	}
	defer func() { _ = stop() }()
	// Require each socket to reach its own handler
	for _, name := range []string{"proxy", "dns"} {
		c, err := net.Dial("unix", filepath.Join(dir, name+".sock"))
		// Name a socket that fails to answer
		if err != nil {
			t.Errorf("dial %s.sock = %v", name, err)
			continue
		}
		got, _ := io.ReadAll(c)
		_ = c.Close()
		// Name a socket that reaches another handler
		if string(got) != name {
			t.Errorf("%s.sock answered %q, want %q", name, got, name)
		}
	}
}

// Stopping the sockets takes their folder away.
func TestHostTakesTheSocketsAwayOnStop(t *testing.T) {
	h := job.Host{Sockets: shortTemp(t)}
	dir, stop, err := h.Listen(t.Context(), func(context.Context, net.Conn) {}, func(context.Context, net.Conn) {})
	// Stop when the sockets fail to open
	if err != nil {
		t.Fatalf("Setup: Listen = %v", err)
	}

	err = stop()

	// Require the folder gone
	if _, statErr := os.Stat(dir); err != nil || !os.IsNotExist(statErr) {
		t.Errorf("stop = %v, folder %v, want nil and gone", err, statErr)
	}
}

// The host's Docker reaches a folder of the host where it lies.
func TestHostSharesAFolderWhereItLies(t *testing.T) {
	dir := t.TempDir()

	got, err := job.Host{}.Share(t.Context(), dir)

	// Require the folder unchanged
	if err != nil || got != dir {
		t.Errorf("Share(%s) = %q, %v, want the folder and nil", dir, got, err)
	}
}

// shortTemp makes a folder with a path short enough for a socket inside it.
func shortTemp(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "job")
	// Stop when the folder stays unmade
	if err != nil {
		t.Fatalf("Setup: MkdirTemp = %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

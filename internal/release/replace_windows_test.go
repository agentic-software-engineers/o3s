package release_test

import (
	"bufio"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	winsys "golang.org/x/sys/windows"

	"github.com/agentic-software-engineers/o3s/internal/release"
)

// holdEnv tells a copy of the test binary to run until its input ends, holding its own file as a running program does.
const holdEnv = "O3S_TEST_HOLD"

// TestHeldBinaryRuns stands in for a running binary when the test binary runs as a copy, and passes otherwise.
func TestHeldBinaryRuns(*testing.T) {
	// Pass at once outside a copy that holds its file
	if os.Getenv(holdEnv) == "" {
		return
	}
	_, _ = os.Stdout.WriteString("running\n")
	_, _ = io.Copy(io.Discard, os.Stdin)
	os.Exit(0)
}

// aRunningCopy runs a copy of the test binary at a path until the test ends, so Windows holds the file as it holds a
// running program's, and hands back the step that ends it.
func aRunningCopy(t *testing.T, path string) func() {
	t.Helper()
	self, err := os.Executable()
	// Stop when the test binary stays unknown
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	data, err := os.ReadFile(self)
	// Stop when the test binary fails to read
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Stop when the copy stays unwritten
	if err := os.WriteFile(path, data, 0o755); err != nil { //nolint:gosec // the test runs its own copy
		t.Fatalf("Setup: %v", err)
	}
	cmd := exec.CommandContext(t.Context(), path, "-test.run=^TestHeldBinaryRuns$")
	cmd.Env = append(os.Environ(), holdEnv+"=1")
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	// Stop when the copy fails to start
	if err := cmd.Start(); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Stop when the copy fails to say it runs
	if line, err := bufio.NewReader(out).ReadString('\n'); err != nil || line != "running\n" {
		t.Fatalf("Setup: the copy said %q, %v", line, err)
	}
	end := func() {
		_ = in.Close()
		_ = cmd.Wait()
	}
	t.Cleanup(end)
	return end
}

// A running binary on Windows moves aside to its old name, hidden, for the new one to take its place.
func TestReplaceMovesARunningBinaryAside(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "o3s.exe")
	aRunningCopy(t, path)
	src := aBinaryAt(t, t.TempDir(), "new", binary)

	err := release.Replace(release.Current(), path, src)

	data, _ := os.ReadFile(path)
	// Stop when the new binary stays out of place
	if err != nil || string(data) != binary {
		t.Fatalf("Replace() = %v, left %q, want the new binary", err, data)
	}
	old, _ := winsys.UTF16PtrFromString(filepath.Join(dir, ".o3s.exe.old"))
	attrs, attrErr := winsys.GetFileAttributes(old)
	// Require the running binary kept aside, hidden
	if attrErr != nil || attrs&winsys.FILE_ATTRIBUTE_HIDDEN == 0 {
		t.Errorf("Replace() left .o3s.exe.old with attributes %#x, %v, want it hidden", attrs, attrErr)
	}
}

// The next run's clean removes the binary an update moved aside once its process has ended.
func TestCleanRemovesARunningBinaryOnceItEnds(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "o3s.exe")
	end := aRunningCopy(t, path)
	src := aBinaryAt(t, t.TempDir(), "new", binary)
	// Stop when the update fails
	if err := release.Replace(release.Current(), path, src); err != nil {
		t.Fatalf("Setup: Replace() = %v", err)
	}
	end()

	release.Clean(release.Current(), path)

	// Require the old binary gone
	if got := names(t, dir); len(got) != 1 || got[0] != "o3s.exe" {
		t.Errorf("Clean() left %q, want o3s.exe alone", got)
	}
}

package release_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/release"
)

// windowsHost is a Windows host on amd64, whose running programs keep their files.
var windowsHost = release.Platform{OS: "windows", Arch: "amd64"}

// aBinaryAt writes a file that plays a binary, in a folder the test owns, and hands back its path.
func aBinaryAt(t *testing.T, dir, name, data string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	// Stop when the binary stays unwritten
	if err := os.WriteFile(path, []byte(data), 0o755); err != nil { //nolint:gosec // the test plays a binary
		t.Fatalf("Setup: %v", err)
	}
	return path
}

// aHeldBinaryAt plays an old binary a running process still holds: a folder with a file in it, which stays put when
// removed, as Windows keeps a running program's file.
func aHeldBinaryAt(t *testing.T, path string) {
	t.Helper()
	// Stop when the held binary stays unmade
	if err := os.MkdirAll(filepath.Join(path, "held"), 0o700); err != nil {
		t.Fatalf("Setup: %v", err)
	}
}

// names lists the files in a folder, hidden ones included, in order.
func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	// Stop when the folder fails to read
	if err != nil {
		t.Fatalf("ReadDir(%s) = %v", dir, err)
	}
	var out []string
	// Name every file
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

// A Windows binary moves aside to its old name, the new one takes its place, and the old one goes where no process
// holds it, leaving the folder as it was.
func TestReplaceMovesAWindowsBinaryAside(t *testing.T) {
	dir := t.TempDir()
	path := aBinaryAt(t, dir, "o3s-rc.exe", "old")
	src := aBinaryAt(t, t.TempDir(), "new", binary)

	err := release.Replace(windowsHost, path, src)

	data, _ := os.ReadFile(path)
	// Require the new binary in place
	if err != nil || string(data) != binary {
		t.Errorf("Replace() = %v, left %q, want the new binary", err, data)
	}
	// Require the folder to hold the binary alone
	if got := names(t, dir); !slices.Equal(got, []string{"o3s-rc.exe"}) {
		t.Errorf("Replace() left %q, want o3s-rc.exe alone", got)
	}
}

// A Windows binary whose earlier old name a running process still holds moves aside to the next free old name.
func TestReplaceTakesTheNextOldNameWhileTheFirstIsHeld(t *testing.T) {
	dir := t.TempDir()
	path := aBinaryAt(t, dir, "o3s.exe", "old")
	aHeldBinaryAt(t, filepath.Join(dir, ".o3s.exe.old"))
	src := aBinaryAt(t, t.TempDir(), "new", binary)

	err := release.Replace(windowsHost, path, src)

	data, _ := os.ReadFile(path)
	// Require the new binary in place
	if err != nil || string(data) != binary {
		t.Errorf("Replace() = %v, left %q, want the new binary", err, data)
	}
	// Require the held binary kept and the moved one gone
	if got := names(t, dir); !slices.Equal(got, []string{".o3s.exe.old", "o3s.exe"}) {
		t.Errorf("Replace() left %q, want the held .o3s.exe.old and o3s.exe", got)
	}
}

// A Windows binary whose folder lacks it lands in place, as a launcher first shipped beside an older binary does.
func TestReplacePutsAMissingWindowsBinaryInPlace(t *testing.T) {
	dir := t.TempDir()
	src := aBinaryAt(t, t.TempDir(), "new", binary)

	err := release.Replace(windowsHost, filepath.Join(dir, "o3sw.exe"), src)

	// Require the new binary alone in the folder
	if got := names(t, dir); err != nil || !slices.Equal(got, []string{"o3sw.exe"}) {
		t.Errorf("Replace() = %v, left %q, want o3sw.exe alone", err, got)
	}
}

// Cleaning on Windows removes every old binary an earlier update moved aside beside the binary, and keeps the ones a
// process still holds and those of another binary.
func TestCleanRemovesTheOldBinariesBesideAWindowsBinary(t *testing.T) {
	dir := t.TempDir()
	path := aBinaryAt(t, dir, "o3s.exe", binary)
	aBinaryAt(t, dir, ".o3s.exe.old", "old")
	aBinaryAt(t, dir, ".o3s.exe.2.old", "older")
	aBinaryAt(t, dir, ".o3s-rc.exe.old", "another")
	aHeldBinaryAt(t, filepath.Join(dir, ".o3s.exe.1.old"))

	release.Clean(windowsHost, path)

	// Require the held binary and the other binary's old one kept beside the binary
	if got := names(t, dir); !slices.Equal(got, []string{".o3s-rc.exe.old", ".o3s.exe.1.old", "o3s.exe"}) {
		t.Errorf("Clean() left %q, want the held one, the other binary's and o3s.exe", got)
	}
}

// A Windows release lands as a pair, the binary and the launcher beside it each swapped for the release's own.
func TestInstallSwapsTheBinaryAndTheLauncher(t *testing.T) {
	dir := t.TempDir()
	path := aBinaryAt(t, dir, "o3s.exe", "old")
	launcher := aBinaryAt(t, dir, "o3sw.exe", "old launcher")
	download := t.TempDir()
	d := release.Download{Binary: aBinaryAt(t, download, "o3s-windows-amd64.exe", binary), Launcher: aBinaryAt(t, download, "o3sw-windows-amd64.exe", "new launcher")}

	err := d.Install(windowsHost, path, launcher)

	got := []string{contentsOf(path), contentsOf(launcher)}
	// Require both of the release's files in place
	if err != nil || !slices.Equal(got, []string{binary, "new launcher"}) {
		t.Errorf("Install() = %v, left %q, want the release's binary and launcher", err, got)
	}
}

// A launcher that fails to follow the binary puts the binary back as it was, so the two always come from one release.
func TestInstallPutsTheBinaryBackWhereTheLauncherFails(t *testing.T) {
	dir := t.TempDir()
	path := aBinaryAt(t, dir, "o3s.exe", "old")
	launcher := aBinaryAt(t, dir, "o3sw.exe", "old launcher")
	download := t.TempDir()
	d := release.Download{Binary: aBinaryAt(t, download, "o3s-windows-amd64.exe", binary), Launcher: filepath.Join(download, "missing.exe")}

	err := d.Install(windowsHost, path, launcher)

	got := []string{contentsOf(path), contentsOf(launcher)}
	// Require the failure, with the binary and the launcher as they were
	if err == nil || !slices.Equal(got, []string{"old", "old launcher"}) {
		t.Errorf("Install() = %v, left %q, want a failure with both as they were", err, got)
	}
}

// contentsOf reads a file, or names that it is missing.
func contentsOf(path string) string {
	data, err := os.ReadFile(path)
	// Name a file that fails to read
	if err != nil {
		return "missing"
	}
	return string(data)
}

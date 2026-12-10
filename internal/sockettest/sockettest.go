// Package sockettest hands tests a short folder for the sockets they and the tools they run place, whose paths have to
// fit the kernel's small limit on a socket's path, whatever the test's name.
package sockettest

import (
	"os"
	"runtime"
	"testing"
)

// Dir makes a short folder, apart from the test's own whose path grows with the test's name, and removes it once the
// test ends. It sits in /tmp on every system but Windows, which stays short where the system's temporary folder is a
// long one as on macOS, and in the system's temporary folder on Windows, which has no /tmp.
func Dir(tb testing.TB) string {
	tb.Helper()
	base := ""
	// Keep the folder in /tmp on every system but Windows
	if runtime.GOOS != "windows" {
		base = "/tmp"
	}
	dir, err := os.MkdirTemp(base, "o3s") //nolint:usetesting // t.TempDir's path grows with the test's name past a socket's path limit
	// Stop when the folder fails to appear
	if err != nil {
		tb.Fatalf("Setup: MkdirTemp = %v", err)
	}
	tb.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

package stacktest

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
)

// homes holds, per test, the o3s home made for it.
var homes sync.Map

// aHome makes an o3s home the way a user does, with o3s built from this branch, and hands back its folder.
//
// The test's home folder, its secrets and its XDG folders point at folders of its own and the binary sits first on its
// PATH, so every command the test starts, the stack's start hook included, works in this home alone. The configuration
// and runtime folders stay the user's own, since the user's service manager reads the home's host service from the one
// and listens in the other.
func aHome(tb testing.TB) string {
	tb.Helper()
	// Hand back the home this test already holds, so its stack keeps one identity
	if dir, ok := homes.Load(tb); ok {
		return dir.(string)
	}
	bin := o3sBinary(tb)
	tb.Setenv("PATH", filepath.Dir(bin)+string(os.PathListSeparator)+os.Getenv("PATH"))
	tb.Setenv("XDG_CONFIG_HOME", userConfig(tb))
	xdg := tb.TempDir()
	// Give every other XDG folder a place of its own, below a folder the home leaves out
	for _, kind := range []string{"STATE", "DATA"} {
		tb.Setenv("XDG_"+kind+"_HOME", filepath.Join(xdg, kind))
	}
	tb.Setenv("O3S_SECRETS_DIR", filepath.Join(xdg, "SECRETS"))
	// Require the user's runtime folder, where the user's service manager listens and the home's sockets live
	if !filepath.IsAbs(os.Getenv("XDG_RUNTIME_DIR")) {
		tb.Fatalf("Setup: XDG_RUNTIME_DIR names no folder, set it to the one a login session names, /run/user/%d", os.Getuid())
	}
	user := tb.TempDir()
	// Open the home folder to read, as a user's own, since the cage's user reads the home through its mount
	if err := os.Chmod(user, 0o755); err != nil { //nolint:gosec // the cage's user reads the home through its mount
		tb.Fatalf("Setup: %v", err)
	}
	tb.Setenv("HOME", user)
	dir := filepath.Join(user, "o3s")
	cmd := exec.CommandContext(tb.Context(), bin, "init", "--dangerously-skip-vm")
	out, err := cmd.CombinedOutput()
	// Stop when the home stays unmade
	if err != nil {
		tb.Fatalf("Setup: o3s init: %v\n%s", err, out)
	}
	ACage(tb)
	homes.Store(tb, dir)
	tb.Cleanup(func() { homes.Delete(tb) })
	tb.Cleanup(func() {
		// Stop the home's host process and remove its service, which outlive the test otherwise
		for _, step := range []string{"stop", "uninstall"} {
			cmd := exec.CommandContext(context.WithoutCancel(tb.Context()), bin, "host", step)
			cmd.Dir = dir
			_ = cmd.Run()
		}
	})
	tb.Cleanup(func() {
		keepLogsOnFailure(tb, dir)
		kept.Delete(tb)
	})
	return dir
}

// userConfig is the user's own configuration folder, the one the user's service manager reads its units from.
func userConfig(tb testing.TB) string {
	tb.Helper()
	// Take the folder the variable names where it is absolute
	if dir := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(dir) {
		return dir
	}
	home, err := os.UserHomeDir()
	// Stop when the user's home folder stays unknown
	if err != nil {
		tb.Fatalf("Setup: UserHomeDir = %v", err)
	}
	return filepath.Join(home, ".config")
}

// o3sBinary builds o3s from this branch for a test, so the home and its start hook run the code under review.
func o3sBinary(tb testing.TB) string {
	tb.Helper()
	path := filepath.Join(tb.TempDir(), "o3s")
	// Name the binary the way Windows finds a program
	if runtime.GOOS == "windows" {
		path += ".exe"
	}
	cmd := exec.CommandContext(tb.Context(), "go", "build", "-buildvcs=false", "-o", path, "./cmd/o3s")
	cmd.Dir = Repo(tb)
	out, err := cmd.CombinedOutput()
	// Stop when the binary fails to build
	if err != nil {
		tb.Fatalf("Setup: build o3s: %v\n%s", err, out)
	}
	// Lay the windowless launcher beside o3s on Windows, where Task Scheduler starts the host process through it
	if runtime.GOOS == "windows" {
		launcher := exec.CommandContext(tb.Context(), "go", "build", "-buildvcs=false", "-ldflags=-H=windowsgui", "-o", filepath.Join(filepath.Dir(path), "o3sw.exe"), "./cmd/o3sw")
		launcher.Dir = Repo(tb)
		// Stop when the launcher fails to build
		if out, err := launcher.CombinedOutput(); err != nil {
			tb.Fatalf("Setup: build o3sw: %v\n%s", err, out)
		}
	}
	return path
}

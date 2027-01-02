package stacktest

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	records "github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
)

// AVMHost makes a bare host for a home's VM, with o3s's state, data and secrets of its own, and installs o3s on it the
// way a user does, with install.sh from release files built from this branch, and hands back the home's empty folder.
// Windows takes o3s built from this branch until its installer joins.
//
// The folders sit below a short temporary folder, since the VM's engine keeps sockets there and socket paths are capped in
// length.
func AVMHost(tb testing.TB) string {
	tb.Helper()
	root := sockettest.Dir(tb)
	// Keep the user's own configuration folder, where the user's service manager reads the home's host service from
	tb.Setenv("XDG_CONFIG_HOME", userConfig(tb))
	// Give every other XDG folder a place of its own
	for _, kind := range []string{"STATE", "DATA"} {
		tb.Setenv("XDG_"+kind+"_HOME", filepath.Join(root, kind))
	}
	// Give the secrets, the one file o3s keeps in the configuration folder, a place of their own too
	tb.Setenv("O3S_SECRETS_DIR", filepath.Join(root, "secrets"))
	release := aRelease(tb)
	tb.Setenv("O3S_RELEASE_URL", fileURL(release))
	bin := filepath.Join(root, "bin")
	// Install o3s with its installer, where the host has one
	if runtime.GOOS != "windows" {
		install := exec.CommandContext(tb.Context(), "sh", filepath.Join(release, "install.sh"), "--no-devcontainer")
		install.Env = append(os.Environ(), "O3S_INSTALL_DIR="+bin, "GH_TOKEN=", "GITHUB_TOKEN=", "GH_CONFIG_DIR="+tb.TempDir())
		out, err := install.CombinedOutput()
		// Stop when the install fails
		if err != nil {
			tb.Fatalf("Setup: install.sh: %v\n%s", err, out)
		}
		tb.Logf("install.sh:\n%s", out)
	} else {
		bin = filepath.Dir(o3sBinary(tb))
	}
	tb.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	o3s := filepath.Join(bin, "o3s")
	tb.Cleanup(func() {
		// Stop the home's host process and remove its service, which outlive the test otherwise
		for _, step := range []string{"stop", "uninstall"} {
			_ = exec.CommandContext(context.WithoutCancel(tb.Context()), o3s, "--home", records.Default, "host", step).Run()
		}
	})
	dir := filepath.Join(root, "home")
	// Stop when the home's folder fails to appear
	if err := os.Mkdir(dir, 0o700); err != nil {
		tb.Fatalf("Setup: %v", err)
	}
	return dir
}

// aRelease lays out the release files a host installs from, o3s built from this branch for this host and for Linux, the system
// its VM runs, the way a bare machine's install reads a local build, and hands back their folder.
func aRelease(tb testing.TB) string {
	tb.Helper()
	dir := tb.TempDir()
	assets := []string{"o3s-linux-" + runtime.GOARCH}
	// Build for this host too, where it runs another system than its VM
	if runtime.GOOS != "linux" {
		assets = append(assets, "o3s-"+runtime.GOOS+"-"+runtime.GOARCH)
	}
	// Build every binary the release holds
	for _, asset := range assets {
		goos := strings.Split(asset, "-")[1]
		// Stop when a build fails
		if out, err := GoBuild(tb, []string{"GOOS=" + goos, "GOARCH=" + runtime.GOARCH, "CGO_ENABLED=" + cgo(goos)}, "-o", filepath.Join(dir, asset), "./cmd/o3s"); err != nil {
			tb.Fatalf("Setup: build %s: %v\n%s", asset, err, out)
		}
		// Sign a macOS build with the entitlements of a release, the virtualization entitlement among them
		if goos == "darwin" {
			entitlements := filepath.Join(Repo(tb), "vz.entitlements")
			sign := exec.CommandContext(tb.Context(), "codesign", "--force", "--entitlements", entitlements, "--sign", "-", filepath.Join(dir, asset))
			// Stop when the build fails to sign
			if out, err := sign.CombinedOutput(); err != nil {
				tb.Fatalf("Setup: codesign %s: %v\n%s", asset, err, out)
			}
		}
	}
	installer, err := os.ReadFile(filepath.Join(Repo(tb), "install.sh"))
	// Stop when the installer fails to read
	if err != nil {
		tb.Fatalf("Setup: %v", err)
	}
	// Stop when the installer stays out of the release
	if err := os.WriteFile(filepath.Join(dir, "install.sh"), installer, 0o600); err != nil {
		tb.Fatalf("Setup: %v", err)
	}
	var sums strings.Builder
	// Name every file's checksum, the way a release lists them
	for _, name := range append(assets, "install.sh") {
		data, err := os.ReadFile(filepath.Join(dir, name))
		// Stop when a release file fails to read
		if err != nil {
			tb.Fatalf("Setup: %v", err)
		}
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(data), name)
	}
	// Stop when the checksums stay unwritten
	if err := os.WriteFile(filepath.Join(dir, "checksums.txt"), []byte(sums.String()), 0o600); err != nil {
		tb.Fatalf("Setup: %v", err)
	}
	return dir
}

// fileURL names a local folder as a file URL, with the leading slash a Windows drive letter needs.
func fileURL(dir string) string {
	path := filepath.ToSlash(dir)
	// Lead a Windows drive letter with the slash a URL's path starts with
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return "file://" + path
}

// O3sIn runs the o3s on PATH in a home's folder, and hands back what it printed on stdout, with stderr in its failure. Its stderr
// lands in the test's log either way, so a run that passes still shows what the VM's engine did and when.
func O3sIn(tb testing.TB, dir string, args ...string) (string, error) {
	tb.Helper()
	return o3sIn(tb.Context(), tb, dir, "", args...)
}

// O3sInReading runs the o3s on PATH in a home's folder as O3sIn does, with the input on its stdin, as a user pipes a
// secret's value in.
func O3sInReading(tb testing.TB, dir, in string, args ...string) (string, error) {
	tb.Helper()
	return o3sIn(tb.Context(), tb, dir, in, args...)
}

// o3sIn runs the o3s on PATH in a home's folder for as long as ctx lasts, with the input on its stdin, as O3sIn does.
func o3sIn(ctx context.Context, tb testing.TB, dir, in string, args ...string) (string, error) {
	tb.Helper()
	cmd := exec.CommandContext(ctx, "o3s", args...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(in)
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	// Log what o3s printed on stderr, where it printed anything
	if stderr.Len() > 0 {
		tb.Logf("o3s %s stderr:\n%s", strings.Join(args, " "), stderr.String())
	}
	// Hand back the failure with what o3s printed on stderr
	if err != nil {
		return stdout.String(), fmt.Errorf("o3s %s: %w\n%s", strings.Join(args, " "), err, stderr.String())
	}
	return stdout.String(), nil
}

// RemoveVMAtEnd removes the home's VM with o3s cage rm --yes once the test ends, on a context that outlives the test's,
// since the test's context ends before its cleanups run.
func RemoveVMAtEnd(tb testing.TB, dir string) {
	tb.Helper()
	tb.Cleanup(func() { _, _ = o3sIn(context.WithoutCancel(tb.Context()), tb, dir, "", "cage", "rm", "--yes") })
}

// cgo is the CGO_ENABLED a release build for a system takes: on for macOS, whose VM runs in Apple's Virtualization
// framework through cgo, and off for every other system.
func cgo(goos string) string {
	// Build macOS with cgo
	if goos == "darwin" {
		return "1"
	}
	return "0"
}

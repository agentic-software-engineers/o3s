//go:build unix

package hostd_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
)

// aVMPlace settles the place of a home in its VM, its VM's vsock socket in a short folder of the test's own.
func aVMPlace(t *testing.T) (hostd.Place, relay.VsockHost) {
	t.Helper()
	t.Setenv("XDG_RUNTIME_DIR", sockettest.Dir(t))
	t.Setenv("XDG_STATE_HOME", sockettest.Dir(t))
	aMachineCA(t)
	v := relay.VsockHost{Socket: filepath.Join(sockettest.Dir(t), filepath.Base(fixture.VsockSocket))}
	p, err := hostd.PlaceInVM(fixture.HomeName, v)
	// Stop when the place fails to settle
	if err != nil {
		t.Fatalf("Setup: PlaceInVM = %v", err)
	}
	return p, v
}

// A home in its VM is served from its files on the host, its cage reaching the host over the VM's vsock alone.
func TestPlaceInVMServesTheHomeFromTheHost(t *testing.T) {
	p, v := aVMPlace(t)

	info, err := os.Stat(p.Home)
	_, cageErr := os.Stat(paths.CageSockets(fixture.HomeName))
	// Require the home's files on the host, open to their owner alone
	if p.Home != paths.HomeFiles(fixture.HomeName) || err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("PlaceInVM home = %q, %v, want %q with mode 0700", p.Home, err, paths.HomeFiles(fixture.HomeName))
	}
	// Require the vsock transport, with the cage's socket folder left to the VM
	if p.Transport != v || !errors.Is(cageErr, os.ErrNotExist) {
		t.Errorf("PlaceInVM transport = %v, cage folder %v, want %v and the folder absent", p.Transport, cageErr, v)
	}
}

// A VM whose vsock socket paths outgrow the kernel's limit is turned away before anything listens.
func TestPlaceInVMRefusesALongVsockPath(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", sockettest.Dir(t))
	t.Setenv("XDG_STATE_HOME", sockettest.Dir(t))
	aMachineCA(t)
	v := relay.VsockHost{Socket: filepath.Join(sockettest.Dir(t), strings.Repeat("v", 100))}

	_, err := hostd.PlaceInVM(fixture.HomeName, v)

	// Require the refusal to name the long path
	if !errors.Is(err, hostd.ErrPathTooLong) {
		t.Errorf("PlaceInVM with a long vsock socket = %v, want ErrPathTooLong", err)
	}
}

package cli

import (
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// The host process of a home whose VM a driver runs serves the home's files on this machine over the VM's vsock.
func TestPlaceOfADrivenHomeServesItsFilesOverTheVsock(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", sockettest.Dir(t))
	t.Setenv("XDG_STATE_HOME", sockettest.Dir(t))
	t.Setenv("XDG_RUNTIME_DIR", "")
	r := homes.VMHome(fixture.HomeName, homes.CloudHypervisor)

	p, err := placeOf(r)

	// Require the home's files on this machine, reached over the VM's vsock
	if want := (vm.CloudHypervisor{}).Vsock(r.VM()); err != nil || p.Home != paths.HomeFiles(fixture.HomeName) || p.Transport != want {
		t.Errorf("placeOf(%+v) = %+v, %v, want home %s over %+v", r, p, err, paths.HomeFiles(fixture.HomeName), want)
	}
}

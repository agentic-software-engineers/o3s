package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/release"
	"github.com/agentic-software-engineers/o3s/internal/vm"
	"github.com/agentic-software-engineers/o3s/test/stacktest"
)

// vmSetting says this machine has to run a home's VM, which a CI job that offers the hypervisor sets, so a test that
// needs the VM fails there where another machine skips it.
const vmSetting = "O3S_REQUIRE_VM"

// A binary built the way a release builds it asks its own release's downloads for the base image of a new home's VM.
func TestAReleaseBinaryMakesItsVMFromItsReleasesImage(t *testing.T) {
	// Leave the check to a machine that runs the home's VM, the step before the image
	if err := vm.Check(vm.Native{}); err != nil {
		// Stop on a machine that has to run it
		if os.Getenv(vmSetting) != "" {
			t.Fatalf("Setup: this machine runs no home's VM, and %s asks for one: %v", vmSetting, err)
		}
		t.Skipf("this machine runs no home's VM: %v", err)
	}
	bin := filepath.Join(t.TempDir(), "o3s")
	// Stop when the binary fails to build
	if out, err := stacktest.GoBuild(t, nil, "-ldflags=-X main.version="+fixture.Version, "-o", bin, "./cmd/o3s"); err != nil {
		t.Fatalf("Setup: build o3s: %v\n%s", err, out)
	}
	var mu sync.Mutex
	var asked []string
	releases := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.URL.Path)
		mu.Unlock()
		http.NotFound(w, r)
	}))
	t.Cleanup(releases.Close)
	home := t.TempDir()
	cmd := exec.CommandContext(t.Context(), bin, "init", "--yes", "--name", fixture.HomeName, "--steps")
	cmd.Env = append(slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "XDG_") || strings.HasPrefix(kv, "O3S_") }),
		"HOME="+home, "O3S_RELEASES_URL="+releases.URL, "O3S_HOST=skip", "O3S_SECRETS_DIR="+filepath.Join(home, "secrets"))

	out, _ := cmd.CombinedOutput()

	// Require the base image's checksum asked of the release's own downloads
	mu.Lock()
	defer mu.Unlock()
	want := "/download/v" + fixture.Version + "/" + release.Current().ImageAsset() + ".sha256"
	if !slices.Contains(asked, want) {
		t.Errorf("o3s init asked the releases for %q, want %q\n%s", asked, want, out)
	}
}

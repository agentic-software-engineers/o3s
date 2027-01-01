//go:build e2e

package vm_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/portable"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
	"github.com/agentic-software-engineers/o3s/internal/standin"
	"github.com/agentic-software-engineers/o3s/test/stacktest"
)

// vmImageSetting names the base image a VM's disk starts from.
const vmImageSetting = "O3S_VM_IMAGE"

// movesIntoANewVM saves the home, removes it with its VM and its secret, and makes it again from the saved folder. The
// first init stops once the home's files are written, since its VM's image is out of reach, and a later one goes on
// from there without the key. The new home holds the settings, the features and the secret of the first, its cage the
// secret's marker and the project's clone.
func (h vmHome) movesIntoANewVM(t *testing.T) {
	// Take the secret off this machine however the move ends
	defer func() { _, _ = h.O3s(t, "", "secret", "rm", fixture.Secret, "--yes") }()
	h.must(t, fixture.TokenValue, "secret", "add", fixture.Secret)
	h.must(t, "", "firewall", "add", fixture.Host, "--port", "443", "--secret", fixture.Secret)
	h.must(t, "", "firewall", "add", fixture.GitHost, "--port", "443")
	h.must(t, "", "project", "add", stacktest.HelloWorld)
	key, err := portable.NewKey()
	// Stop when the key fails to come about
	if err != nil {
		t.Fatalf("Setup: NewKey() = %v", err)
	}
	// Stop when the home stays without the key, which its save then takes with no terminal to show a new one
	if err := key.Keep(homes.Default); err != nil {
		t.Fatalf("Setup: Keep() = %v", err)
	}
	wantSettings, wantOwn := h.madeFrom(t)
	folder := filepath.Join(t.TempDir(), fixture.HomeName)
	h.must(t, "", "save", folder)
	h.must(t, "", "cage", "rm", "--yes")
	h.must(t, "", "secret", "rm", fixture.Secret, "--yes")

	image := os.Getenv(vmImageSetting)
	t.Setenv(vmImageSetting, filepath.Join(t.TempDir(), "absent"))
	out, err := h.O3s(t, key.Identity, "init", "--from", folder, "--yes")
	// Stop when init ends any other way than by naming the command that goes on
	if err == nil || !strings.Contains(out, "init --from "+folder) {
		t.Fatalf("o3s init --from without the VM's image = %v\n%s\nwant a failure that names the command to go on with", err, out)
	}
	t.Setenv(vmImageSetting, image)
	// Finish the VM and load this commit's images in it, which the cage the saved projects are cloned into starts from
	h.must(t, "", "init")
	stacktest.ACageIn(t, h.dir)
	out = h.must(t, "", "init", "--from", folder, "--yes")

	// Report a project left for later
	if strings.Contains(out, "Still to clone") {
		t.Errorf("o3s init --from printed:\n%s\nwant every project cloned", out)
	}
	gotSettings, gotOwn := h.madeFrom(t)
	// Require the settings of the first home
	if diff := cmp.Diff(wantSettings, gotSettings); diff != "" {
		t.Errorf("the settings (-saved +restored):\n%s", diff)
	}
	// Require the features and the variables of the first home
	if diff := cmp.Diff(wantOwn, gotOwn); diff != "" {
		t.Errorf("the features and variables (-saved +restored):\n%s", diff)
	}
	path, err := secrets.Path()
	// Stop when the secrets file's place stays unknown
	if err != nil {
		t.Fatalf("Path() = %v", err)
	}
	store, err := secrets.Load(path)
	// Require the secret's value back on this machine
	if value, _ := store.Value(fixture.Secret); err != nil || value != fixture.TokenValue {
		t.Errorf("the secret on this machine = %v, want the saved value", err)
	}
	marker, err := h.InCage(t, `. /etc/profile.d/o3s-secrets.sh && printenv `+fixture.Secret)
	// Require the secret's marker in the cage
	if err != nil || !standin.IsMarker(strings.TrimSpace(marker)) {
		t.Errorf("%s in the new cage = %v, want the secret's marker", fixture.Secret, err)
	}
	// Require the project's files in the new cage
	if out, err := h.InCage(t, "test -f "+stacktest.HelloWorldPath+"/README"); err != nil {
		t.Errorf("README in the new cage = %v\n%s", err, out)
	}
	// Require the project listed
	if listed := h.must(t, "", "project"); !strings.Contains(listed, stacktest.HelloWorldName+"  "+stacktest.HelloWorldPath) {
		t.Errorf("o3s project = %q, want %s at %s", listed, stacktest.HelloWorldName, stacktest.HelloWorldPath)
	}
}

// must runs o3s in the home's folder, with the input on its stdin, and hands back what it printed.
func (h vmHome) must(t *testing.T, in string, args ...string) string {
	t.Helper()
	out, err := h.O3s(t, in, args...)
	// Stop when o3s fails
	if err != nil {
		t.Fatalf("o3s %s = %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

// madeFrom reads what the home is made from: its settings, and its features with its variables as JSON.
func (h vmHome) madeFrom(t *testing.T) (config.Config, string) {
	t.Helper()
	dir := filepath.Dir(h.Settings(t))
	c, err := config.Load(dir)
	// Stop when the settings fail to read
	if err != nil {
		t.Fatalf("read the home's settings = %v", err)
	}
	read, err := portable.Read(dir)
	// Stop when the dev container config fails to read
	if err != nil {
		t.Fatalf("read the home's features = %v", err)
	}
	own, err := json.Marshal(read.Own)
	// Stop when the features fail to encode
	if err != nil {
		t.Fatalf("encode the home's features = %v", err)
	}
	return c, string(own)
}

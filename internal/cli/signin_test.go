package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/grants"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/menu"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/registry"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
)

// signInSettings are settings whose host binds a secret and a sign-in, beside a sign-in whose tool checks its tokens.
var signInSettings = fmt.Sprintf(`{"$schema": "./.devcontainer/o3s.schema.json", "stores": [], "hosts": [
  {"name": %[1]q, "ports": [%[2]d], "secrets": [{"name": %[3]q, "inject": ["header"]}, {"name": %[4]q, "inject": ["header"]}], "neededBy": {"run": ["user"]}}
], "oauth": [
  {"name": %[4]q, "token": %[6]q, "neededBy": ["user"]},
  {"name": %[5]q, "token": %[6]q, "standins": false, "neededBy": ["user"]}
]}`, fixture.Host, fixture.Port, fixture.Secret, fixture.SignIn, fixture.VerifiedSignIn, fixture.TokenEndpoint)

// aHomeWithSignIns makes a recorded home the test works in, with the sign-in settings and secrets of its own.
func aHomeWithSignIns(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	recorded(t, dir)
	t.Chdir(dir)
	t.Setenv("O3S_SECRETS_DIR", t.TempDir())
	// Stop when the settings stay unwritten
	if err := os.WriteFile(filepath.Join(dir, config.File), []byte(signInSettings), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return dir
}

// The menu knows every sign-in with whether its tool takes stand-ins, passes its tokens through and holds a grant, and
// lists no sign-in among the secrets, as a sign-in holds no value.
func TestMenuHomeReadsEverySignIn(t *testing.T) {
	aHomeWithSignIns(t)
	state := paths.Home(homes.Default)
	err := os.MkdirAll(state, 0o700)
	// Write the grant once its folder stands
	if err == nil {
		err = os.WriteFile(filepath.Join(state, grants.File), fmt.Appendf(nil, `{"grants": [{"id": "grant", "name": %q}]}`, fixture.SignIn), 0o600)
	}
	// Stop when the grant stays unwritten
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}

	got := menuHome(t.Context(), newCatalogs(t.Context()), nil)

	want := []menu.SignIn{{Name: fixture.SignIn, StandIns: true, SignedIn: true}, {Name: fixture.VerifiedSignIn}}
	// Report the sign-ins read otherwise
	if diff := cmp.Diff(want, got.SignIns); diff != "" {
		t.Errorf("menuHome() sign-ins (-want +got):\n%s", diff)
	}
	// Require the secret alone among the secrets
	if diff := cmp.Diff([]menu.Secret{{Name: fixture.Secret}}, got.Secrets); diff != "" {
		t.Errorf("menuHome() secrets (-want +got):\n%s", diff)
	}
}

// A feature's host that binds a sign-in names it without the mark of a waiting secret, and waits for no value of it.
func TestAddLinesWaitForNoSignIn(t *testing.T) {
	s := registry.Setup{
		Hosts: []registry.Host{{Name: fixture.Host, Ports: []int{fixture.Port}, Secrets: []config.Binding{{Name: fixture.Secret}, {Name: fixture.SignIn}}}},
		OAuth: []registry.OAuth{{Name: fixture.SignIn, Token: fixture.TokenEndpoint}},
	}

	lines, waiting := addLines(s, secrets.Store{})

	// Require the secret alone among the waiting ones
	if diff := cmp.Diff([]string{fixture.Secret}, waiting); diff != "" {
		t.Errorf("addLines() waiting (-want +got):\n%s", diff)
	}
	// Require the sign-in named without the mark
	if !slices.ContainsFunc(lines, func(l string) bool { return strings.HasSuffix(l, "  "+fixture.SignIn) }) {
		t.Errorf("addLines() = %q, want %s named without a mark", lines, fixture.SignIn)
	}
}

// The warning about secrets that wait for their value names the secret and leaves the sign-in out.
func TestWaitingLeavesTheSignInsOut(t *testing.T) {
	dir := aHomeWithSignIns(t)
	var errOut strings.Builder

	waiting(&errOut, dir)

	// Require the secret named and the sign-in left out
	if !strings.Contains(errOut.String(), fixture.Secret+" waits") || strings.Contains(errOut.String(), fixture.SignIn) {
		t.Errorf("waiting() = %q, want %s alone", errOut.String(), fixture.Secret)
	}
}

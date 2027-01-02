//go:build unix

package cli_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/cli"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/devcontainer"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/portable"
	"github.com/agentic-software-engineers/o3s/internal/rights"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
	"github.com/agentic-software-engineers/o3s/internal/vm"
)

// aSavedHome saves a home with a secret, a variable and two projects, and hands back the folder, the key the save
// showed, and the settings of the home.
func aSavedHome(t *testing.T) (string, string, config.Config) {
	t.Helper()
	dir := aHomeWithProjects(t)
	aSOPS(t)
	aSecret(t)
	folder := filepath.Join(t.TempDir(), fixture.HomeName)
	key := regexp.MustCompile(`AGE-SECRET-KEY-PQ-1\S+`).FindString(save(t, folder))
	c, err := config.Load(dir)
	// Stop when the save showed no key or the settings fail to read
	if key == "" || err != nil {
		t.Fatalf("Setup: key %q, settings %v", key, err)
	}
	return folder, key, c
}

// anotherMachine moves the test to a machine that holds no home and no secret, whose driver keeps a home's files and
// leaves its VM alone, and hands back the folder of its secrets.
func anotherMachine(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("O3S_SECRETS_DIR", dir)
	t.Chdir(t.TempDir())
	filesAloneFor(t, vm.Native{}.Engine())
	return dir
}

// initFrom runs init from a folder with the input on its stdin, and hands back its status and everything it printed.
func initFrom(t *testing.T, in, folder string, args ...string) (int, string) {
	t.Helper()
	var out strings.Builder
	status := cli.Run(t.Context(), append([]string{"init", "--from", folder}, args...), cli.Streams{In: strings.NewReader(in), Out: &out, Err: &out})
	return status, out.String()
}

// storedSecret reads the value this machine holds for the test's secret.
func storedSecret(t *testing.T) string {
	t.Helper()
	store, err := secrets.Load(filepath.Join(os.Getenv("O3S_SECRETS_DIR"), secrets.File))
	// Stop when the secrets fail to read
	if err != nil {
		t.Fatalf("read the secrets = %v", err)
	}
	value, _ := store.Value(fixture.Secret)
	return value
}

// A saved home comes back on another machine with its settings, its variable and its secret, shows all it brings first,
// saves to the same key again, and names the project still to clone with the command that goes on.
func TestInitMakesTheHomeAFolderKeeps(t *testing.T) {
	folder, key, want := aSavedHome(t)
	anotherMachine(t)

	status, out := initFrom(t, key, folder, "--yes")

	// Stop when init fails
	if status != 0 {
		t.Fatalf("o3s init --from = %d, output:\n%s", status, out)
	}
	r, err := homes.Load(homes.Default)
	// Stop when the machine keeps no record of the home
	if err != nil {
		t.Fatalf("Load() = %v, output:\n%s", err, out)
	}
	got, err := config.Load(r.Path)
	// Require the settings
	if diff := cmp.Diff(want, got); err != nil || diff != "" {
		t.Errorf("the settings = %v (-want +got):\n%s", err, diff)
	}
	dc, err := devcontainer.Load(r.Path)
	// Stop when the config fails to read
	if err != nil {
		t.Fatalf("read the config = %v", err)
	}
	// Require the variable
	if value, ok := dc.Env(fixture.PlainName); !ok || value != fixture.Message {
		t.Errorf("%s = %q, %t, want %q", fixture.PlainName, value, ok, fixture.Message)
	}
	// Require the secret's value
	if value := storedSecret(t); value != fixture.TokenValue {
		t.Errorf("%s = %q, want the saved value", fixture.Secret, value)
	}
	// Require the key's public half for the next save
	if _, ok, err := portable.LoadKey(r.Name); !ok || err != nil {
		t.Errorf("LoadKey() = %t, %v, want the key the home was saved to", ok, err)
	}
	// Require the host with its secret, the variable and the project shown, and the command that goes on
	for _, line := range []string{"  Allowed " + fixture.Host + ":443, with " + fixture.Secret, "  Variable " + fixture.PlainName + "=" + fixture.Message, "  Project github.com/" + fixture.Repo + " from https://" + fixture.Host + "/" + fixture.Repo + ".git", "Still to clone: github.com/" + fixture.Repo + "\n", "  o3s init --from " + folder + "\n"} {
		// Report a line the output lacks
		if !strings.Contains(out, line) {
			t.Errorf("o3s init --from printed\n%s\nwant %q", out, line)
		}
	}
	// Report a secret's value or a key on the screen
	if strings.Contains(out, fixture.TokenValue) || strings.Contains(out, key) {
		t.Error("o3s init --from printed the secret's value or the key")
	}
}

// The rights the host read for a saved secret come back with it, so the new home shows them before the secret is set
// again, and a secret this machine holds another value for leaves its saved rights out.
func TestInitBringsTheRightsTheHostRead(t *testing.T) {
	read := rights.Rights{Kind: rights.Classic, Rights: []string{fixture.Right}, Read: fixture.Now}
	for name, c := range map[string]struct {
		own  bool
		want map[string]rights.Rights
	}{
		"saved": {want: map[string]rights.Rights{fixture.Secret: read}},
		"kept":  {own: true, want: map[string]rights.Rights{}},
	} {
		t.Run(name, func(t *testing.T) {
			folder, key := aSavedHomeWithRights(t, read)
			machine := anotherMachine(t)
			// Hold another value on this machine where the case keeps its own
			if c.own {
				// Stop when the machine's own value stays unwritten
				if err := os.WriteFile(filepath.Join(machine, secrets.File), []byte(fixture.Secret+"="+fixture.SecretValue+"\n"), 0o600); err != nil {
					t.Fatalf("Setup: %v", err)
				}
			}

			status, out := initFrom(t, key, folder, "--yes")

			r, err := homes.Load(homes.Default)
			// Stop when init fails or the machine keeps no record of the home
			if status != 0 || err != nil {
				t.Fatalf("o3s init --from = %d, %v, output:\n%s", status, err, out)
			}
			got, err := rights.Load(hostd.Locate(r.Name, r.Path).Rights())
			// Require the rights of each secret whose saved value came back
			if err != nil || !cmp.Equal(c.want, got) {
				t.Errorf("the rights = %+v, %v, want %+v", got, err, c.want)
			}
		})
	}
}

// The rights of the saved secrets travel inside the encrypted secrets alone, so the plain files of the folder name none
// of them.
func TestSaveKeepsTheRightsOutOfThePlainFiles(t *testing.T) {
	folder, _ := aSavedHomeWithRights(t, rights.Rights{Kind: rights.Classic, Rights: []string{fixture.Right}, Read: fixture.Now})

	data, err := os.ReadFile(filepath.Join(folder, portable.File))
	var plain map[string]json.RawMessage
	// Stop when the plain file stays unread
	if err != nil || json.Unmarshal(data, &plain) != nil {
		t.Fatalf("the saved %s = %v, %s", portable.File, err, data)
	}
	// Require the plain file without the rights
	if _, named := plain["rights"]; named {
		t.Errorf("the saved %s names the rights:\n%s", portable.File, data)
	}
}

// aSavedHomeWithRights saves a home with a secret whose rights the host read, and hands back the folder and the key the
// save showed.
func aSavedHomeWithRights(t *testing.T, read rights.Rights) (string, string) {
	t.Helper()
	dir := aHomeWithProjects(t)
	aSOPS(t)
	aSecret(t)
	r, err := homes.Load(homes.Default)
	// Stop when the home keeps no record or its rights stay unwritten
	if err != nil || rights.Keep(hostd.Locate(r.Name, dir).Rights(), fixture.Secret, read) != nil {
		t.Fatalf("Setup: %v", err)
	}
	folder := filepath.Join(t.TempDir(), fixture.HomeName)
	key := regexp.MustCompile(`AGE-SECRET-KEY-PQ-1\S+`).FindString(save(t, folder))
	// Stop when the save showed no key
	if key == "" {
		t.Fatal("Setup: the save showed no key")
	}
	return folder, key
}

// A machine that holds another value for a secret keeps it, and init names it.
func TestInitKeepsASecretThisMachineHolds(t *testing.T) {
	folder, key, _ := aSavedHome(t)
	machine := anotherMachine(t)
	// Stop when the machine's own value stays unwritten
	if err := os.WriteFile(filepath.Join(machine, secrets.File), []byte(fixture.Secret+"="+fixture.SecretValue+"\n"), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	status, out := initFrom(t, key, folder, "--yes")

	// Require the machine's value, and its name in the output
	if value := storedSecret(t); status != 0 || value != fixture.SecretValue || !strings.Contains(out, "differs from the saved one: "+fixture.Secret) {
		t.Errorf("o3s init --from = %d with %s = %q, output:\n%s\nwant this machine's value kept and named", status, fixture.Secret, value, out)
	}
}

// A home whose key is lost comes back without its secrets, and init says so.
func TestInitLeavesTheSecretsOutWithoutTheKey(t *testing.T) {
	folder, _, _ := aSavedHome(t)
	anotherMachine(t)

	status, out := initFrom(t, "", folder, "--yes")

	// Require the home, without the value
	if _, err := homes.Load(homes.Default); status != 0 || err != nil || !strings.Contains(out, "Left the secrets out") {
		t.Errorf("o3s init --from = %d, %v, output:\n%s\nwant the home without its secrets", status, err, out)
	}
}

// A folder with a wrong key, without a confirmation, or with a part no save writes makes no home.
func TestInitMakesNoHomeFromAFolderItTurnsAway(t *testing.T) {
	saved, key, _ := aSavedHome(t)
	for name, tt := range map[string]struct {
		in   string
		args []string
		rest string
	}{
		"wrong key":                    {in: fixture.Message, args: []string{"--yes"}},
		"no confirmation":              {in: key},
		"a field of another release":   {in: key, args: []string{"--yes"}, rest: `{"projects": [], "later": true}`},
		"a variable of another form":   {in: key, args: []string{"--yes"}, rest: `{"containerEnv": {"` + fixture.PlainName + `": ["` + fixture.Message + `"]}, "projects": []}`},
		"features of another form":     {in: key, args: []string{"--yes"}, rest: `{"features": ["` + fixture.Message + `"], "projects": []}`},
		"a project outside its folder": {in: key, args: []string{"--yes"}, rest: `{"projects": [{"name": "github.com/../..", "remote": "https://` + fixture.Host + `/` + fixture.Repo + `"}]}`},
		"a remote with credentials":    {in: key, args: []string{"--yes"}, rest: `{"projects": [{"name": "github.com/` + fixture.Repo + `", "remote": "https://user:secret@` + fixture.Host + `/` + fixture.Repo + `"}]}`},
		"a remote that runs a program": {in: key, args: []string{"--yes"}, rest: `{"projects": [{"name": "github.com/` + fixture.Repo + `", "remote": "ext::sh -c id"}]}`},
	} {
		t.Run(name, func(t *testing.T) {
			folder := t.TempDir()
			// Stop when the copy of the folder fails
			if err := os.CopyFS(folder, os.DirFS(saved)); err != nil {
				t.Fatalf("Setup: %v", err)
			}
			// Put the broken file in the saved one's place
			if tt.rest != "" {
				// Stop when the file stays unwritten
				if err := os.WriteFile(filepath.Join(folder, portable.File), []byte(tt.rest), 0o600); err != nil {
					t.Fatalf("Setup: %v", err)
				}
			}
			anotherMachine(t)

			status, out := initFrom(t, tt.in, folder, tt.args...)

			// Require a failure and a machine without a home or a secret
			if status == 0 || len(homes.List()) != 0 || storedSecret(t) != "" {
				t.Errorf("o3s init --from = %d with the homes %v, output:\n%s\nwant no home and no secret", status, homes.List(), out)
			}
		})
	}
}

// A home this machine keeps stays as it is, whatever a folder holds under its name.
func TestInitLeavesAHomeThisMachineKeeps(t *testing.T) {
	folder, key, _ := aSavedHome(t)

	status, out := initFrom(t, key, folder, "--yes")

	// Require a usage error that names the home
	if status != 2 || !strings.Contains(out, "keeps the home "+homes.Default+" already") {
		t.Errorf("o3s init --from = %d, output:\n%s\nwant it turned away", status, out)
	}
}

// A text in the folder that would redraw the terminal shows with a mark in the place of its control signs.
func TestInitShowsNoControlSignsOfAFolder(t *testing.T) {
	folder, key, _ := aSavedHome(t)
	// Stop when the file stays unwritten
	if err := os.WriteFile(filepath.Join(folder, portable.File), []byte(`{"containerEnv": {"`+fixture.PlainName+`": "\u001b[2J\u202ehidden"}, "projects": []}`), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	anotherMachine(t)

	status, out := initFrom(t, key, folder, "--yes")

	// Require the text without its signs
	if status != 0 || strings.ContainsAny(out, "\u001b\u202e") || !strings.Contains(out, fixture.PlainName+"=\ufffd[2J\ufffdhidden") {
		t.Errorf("o3s init --from = %d, output:\n%q\nwant the control signs marked", status, out)
	}
}

// Init goes on with a home it began from the same folder without asking for the key again, and keeps what the user
// changed meanwhile.
func TestInitGoesOnWithAHomeItBegan(t *testing.T) {
	folder, key, _ := aSavedHome(t)
	anotherMachine(t)
	// Stop when the first init leaves no home
	if status, out := initFrom(t, key, folder, "--yes"); status != 0 {
		t.Fatalf("Setup: o3s init --from = %d, output:\n%s", status, out)
	}
	r, err := homes.Load(homes.Default)
	// Stop when the machine keeps no record of the home
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	c, err := config.Load(r.Path)
	c.OCSF = true
	// Stop when the change stays unwritten
	if err != nil || c.Save(r.Path) != nil {
		t.Fatalf("Setup: change the settings = %v", err)
	}

	status, out := initFrom(t, "", folder, "--yes")

	got, err := config.Load(r.Path)
	// Require init to go on to the project, the user's change kept
	if status != 0 || err != nil || !got.OCSF || !strings.Contains(out, "Still to clone: ") || strings.Contains(out, "Left the secrets out") {
		t.Errorf("o3s init --from again = %d, %v, with the change kept %t, output:\n%s\nwant it to go on", status, err, got.OCSF, out)
	}
	// Stop when the folder stays as it was
	if err := os.WriteFile(filepath.Join(folder, portable.File), []byte(`{"projects": []}`), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Require another saved home turned away
	if status, out := initFrom(t, "", folder, "--yes"); status != 2 {
		t.Errorf("o3s init --from a changed folder = %d, output:\n%s\nwant it turned away", status, out)
	}
}

// Init leaves a home in the folder the new one would take as it is, where the machine keeps no record of it.
func TestInitLeavesAHomeWithoutARecord(t *testing.T) {
	folder, key, _ := aSavedHome(t)
	anotherMachine(t)
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	dir := filepath.Join(state, "o3s", "homes", homes.Default, "o3s")
	// Stop when the home stays unmade
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	settings := filepath.Join(dir, config.File)
	c := config.New()
	// Stop when its settings stay unwritten
	if err := c.Save(dir); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	before, _ := os.ReadFile(settings)

	status, out := initFrom(t, key, folder, "--yes")

	after, err := os.ReadFile(settings)
	// Require a usage error and the settings as they were
	if status != 2 || err != nil || string(after) != string(before) {
		t.Errorf("o3s init --from = %d, %v, output:\n%s\nwant the home left as it is", status, err, out)
	}
}

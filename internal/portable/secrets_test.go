package portable_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/agekey"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/portable"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
	"github.com/agentic-software-engineers/o3s/internal/sops"
)

// sealer stands for SOPS: it records what it encrypts and to whom, and hands back a marker.
type sealer struct {
	sops.Tool
	name, plain, recipient string
}

// sealed is what the sealer hands back for any document.
const sealed = "ENC[document]"

// Encrypt records the document and hands back the marker.
func (s *sealer) Encrypt(_ context.Context, name string, plain []byte, recipient string) ([]byte, error) {
	s.name, s.plain, s.recipient = name, string(plain), recipient
	return []byte(sealed), nil
}

// The secrets of a home are those its settings name for a host in either phase or for a job, each with its value, and
// the age keys they name; the user's other secrets, and one without a value, stay out.
func TestReadSecretsTakesWhatTheSettingsName(t *testing.T) {
	keys := t.TempDir()
	_, err := agekey.Create(keys, fixture.AgeKey)
	// Stop when the key stays unmade
	if err != nil {
		t.Fatalf("Setup: Create() = %v", err)
	}
	identity, err := agekey.Identity(keys, fixture.AgeKey)
	// Stop when the key fails to read
	if err != nil {
		t.Fatalf("Setup: Identity() = %v", err)
	}
	var store secrets.Store
	// Store a value for every secret, one of which the settings leave unnamed
	for _, name := range []string{fixture.Secret, fixture.OtherSecret, fixture.NewSecret, fixture.PlainName, "UNNAMED"} {
		// Stop when the value stays out
		if _, err := store.Set(name, fixture.TokenValue); err != nil {
			t.Fatalf("Setup: Set(%s) = %v", name, err)
		}
	}
	c := config.Config{
		Hosts: []config.Host{
			{Name: fixture.Host, Secrets: []config.Binding{{Name: fixture.Secret}, {Name: "VALUELESS"}, {Name: "SIGN_IN"}}, NeededBy: config.NeededBy{Run: []string{"user"}}},
			{Name: fixture.OtherHost, Secrets: []config.Binding{{Name: fixture.OtherSecret, NeededBy: &config.NeededBy{Build: []string{"user"}}}}, NeededBy: config.NeededBy{Build: []string{"user"}}},
		},
		OAuth: []config.OAuth{{Name: "SIGN_IN"}},
		Jobs:  []config.Job{{Plain: []string{fixture.PlainName}, Secrets: []config.JobSecret{{Name: fixture.NewSecret}}}},
		Keys:  []config.Key{{Name: fixture.AgeKey, Kind: config.KeyAge}, {Name: "elsewhere", Kind: config.KeyAge}, {Name: fixture.Key, Kind: config.KeySSH}},
	}

	got, missing, err := portable.ReadSecrets(c, store, keys)

	want := portable.Secrets{
		Keys:    map[string]string{fixture.AgeKey: identity},
		Secrets: map[string]string{fixture.Secret: fixture.TokenValue, fixture.OtherSecret: fixture.TokenValue, fixture.NewSecret: fixture.TokenValue, fixture.PlainName: fixture.TokenValue},
	}
	// Require what the settings name alone
	if diff := cmp.Diff(want, got); err != nil || diff != "" {
		t.Errorf("ReadSecrets() = %v (-want +got):\n%s", err, diff)
	}
	// Require the secret without a value and the key elsewhere named, and the sign-in left aside
	if diff := cmp.Diff(portable.Missing{Secrets: []string{"VALUELESS"}, Keys: []string{"elsewhere"}}, missing); diff != "" {
		t.Errorf("ReadSecrets() names as missing (-want +got):\n%s", diff)
	}
}

// The secrets reach the folder through SOPS alone, encrypted to the recipient, and a home that keeps nothing secret
// takes the file of an earlier save away.
func TestWriteKeepsTheSecretsEncrypted(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, portable.SecretsFile)
	s := &sealer{}

	err := portable.Secrets{Keys: map[string]string{}, Secrets: map[string]string{fixture.Secret: fixture.TokenValue}}.Write(t.Context(), s, dir, fixture.AgeRecipient)

	got, _ := os.ReadFile(path)
	want := sealer{name: portable.SecretsFile, plain: `{"keys":{},"secrets":{"` + fixture.Secret + `":"` + fixture.TokenValue + `"}}`, recipient: fixture.AgeRecipient}
	// Require the encrypted document in the file, and the plain one with SOPS alone
	if err != nil || string(got) != sealed || *s != want {
		t.Errorf("Write() = %v, file %q, encrypted %+v, want %q and %+v", err, got, *s, sealed, want)
	}

	// Save twice, the second time over no file
	for range 2 {
		err = portable.Secrets{}.Write(t.Context(), s, dir, "")
		_, missing := os.Stat(path)
		// Require the file gone
		if err != nil || !errors.Is(missing, fs.ErrNotExist) {
			t.Errorf("Write() of nothing = %v, with the file %v, want it gone", err, missing)
		}
	}
}

// A kept key reads back with its public half alone, and no file of the home's state holds the private one.
func TestKeepHoldsThePublicHalfAlone(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	_, before, err := portable.LoadKey(fixture.HomeName)
	// Require a home that is yet to save to hold none
	if before || err != nil {
		t.Errorf("LoadKey() before a save = %t, %v, want none", before, err)
	}
	made, err := portable.NewKey()
	// Stop when the key stays unmade
	if err != nil || made.Identity == "" {
		t.Fatalf("NewKey() = %v, want both halves", err)
	}

	err = made.Keep(fixture.HomeName)

	got, ok, loadErr := portable.LoadKey(fixture.HomeName)
	// Require the public half
	if want := (portable.Key{Recipient: made.Recipient}); err != nil || loadErr != nil || !ok || got != want {
		t.Errorf("LoadKey() = %+v, %t, %v after Keep() = %v, want %+v", got, ok, loadErr, err, want)
	}
	// Look through every file of the state
	for path, text := range files(t, paths.Home(fixture.HomeName)) {
		// Report a file with the private half
		if strings.Contains(text, made.Identity) {
			t.Errorf("%s holds the private half", path)
		}
	}
}

// files reads every file in a folder.
func files(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	// Stop when the folder stays unread or empty
	if err != nil || len(entries) == 0 {
		t.Fatalf("ReadDir(%s) = %d entries, %v", dir, len(entries), err)
	}
	out := map[string]string{}
	// Read every file
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		// Stop when a file stays unread
		if err != nil {
			t.Fatalf("ReadFile() = %v", err)
		}
		out[e.Name()] = string(data)
	}
	return out
}

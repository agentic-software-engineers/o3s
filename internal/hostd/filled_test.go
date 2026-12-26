//go:build unix

package hostd_test

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
	"github.com/agentic-software-engineers/o3s/internal/standin"
)

// aKeyedPlace hands a test a place whose state holds the fixture home's key, so the markers the list names are known.
func aKeyedPlace(t *testing.T) hostd.Place {
	t.Helper()
	p := aPlace(t)
	// Stop when the key stays unwritten
	if err := os.WriteFile(p.MarkerKey(), []byte(fixture.MarkerKey), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return p
}

// listed is the list's lines for the secrets, each beside its marker under the fixture home's key.
func listed(names ...string) string {
	var b strings.Builder
	// Write a line for each secret
	for _, name := range names {
		b.WriteString(name + "=" + standin.Marker(fixture.MarkerKey, name) + "\n")
	}
	return b.String()
}

// aSecretsStore hands a test the secrets file the host process reads, holding a value for two names and none for a
// third, with the store it holds.
func aSecretsStore(t *testing.T) (string, secrets.Store) {
	t.Helper()
	dir := sockettest.Dir(t)
	t.Setenv("O3S_SECRETS_DIR", dir)
	path := filepath.Join(dir, secrets.File)
	content := fixture.Secret + "=" + fixture.SecretValue + "\n" + fixture.OtherSecret + "=" + fixture.SecretValue + "\n" + fixture.NewSecret + "=\n"
	// Stop when the secrets file stays unwritten
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	store, err := secrets.Load(path)
	// Stop when the secrets file stays unread
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return path, store
}

// bindSecrets writes the home's allowlist with a host the cage needs for each secret given.
func bindSecrets(t *testing.T, p hostd.Place, names ...string) {
	t.Helper()
	c := config.New()
	hosts := []string{fixture.Host, fixture.OtherHost, fixture.ThirdHost}
	// Bind each secret on a host of its own
	for i, name := range names {
		_, _ = c.Allow(config.Change{Name: hosts[i], Secrets: []config.Binding{{Name: name}}})
	}
	// Stop when the allowlist stays unwritten
	if err := c.Save(p.Home); err != nil {
		t.Fatalf("Setup: %v", err)
	}
}

// serving runs the host process for the place until the test ends, waiting for it to answer.
func serving(t *testing.T, p hostd.Place) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	t.Cleanup(func() {
		cancel()
		<-done
	})
	go func() {
		defer close(done)
		_ = hostd.Serve(ctx, p, hostd.ServeOptions{Version: fixture.Version, Log: slog.New(slog.DiscardHandler)})
	}()
	_ = answering(t, p)
}

// filledSoon waits for the list beside the home's allowlist to read as wanted, and hands back what it read last.
func filledSoon(p hostd.Place, want string) string {
	deadline := time.Now().Add(5 * time.Second)
	// Read the list again until it reads as wanted or the time runs out
	for {
		data, _ := os.ReadFile(filepath.Join(p.Home, secrets.FilledFile))
		// Hand back the list once it reads as wanted or the wait is over
		if string(data) == want || time.Now().After(deadline) {
			return string(data)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// The host process names the bound secrets that hold a value beside the home's allowlist before it answers, each with
// its own marker under the home's key, so the cage finds the list as it starts, and leaves out a secret the home binds
// nowhere.
func TestServeListsTheFilledSecretsBeforeItAnswers(t *testing.T) {
	p := aKeyedPlace(t)
	_, _ = aSecretsStore(t)
	bindSecrets(t, p, fixture.Secret, fixture.NewSecret)

	serving(t, p)

	data, err := os.ReadFile(filepath.Join(p.Home, secrets.FilledFile))
	// Require the bound name that holds a value alone, beside its marker
	if want := fixture.Secret + "=" + fixture.SecretMarker + "\n"; err != nil || string(data) != want {
		t.Errorf("list = %q, %v, want %q", data, err, want)
	}
}

// The host process draws the home's key where its state holds none, and names each secret's marker under it.
func TestServeDrawsTheKeyTheMarkersComeFrom(t *testing.T) {
	p := aPlace(t)
	_, _ = aSecretsStore(t)
	bindSecrets(t, p, fixture.Secret)

	serving(t, p)

	key, keyErr := os.ReadFile(p.MarkerKey())
	data, err := os.ReadFile(filepath.Join(p.Home, secrets.FilledFile))
	// Require a drawn key and the secret's marker under it
	if want := fixture.Secret + "=" + standin.Marker(strings.TrimSpace(string(key)), fixture.Secret) + "\n"; keyErr != nil || len(key) == 0 || err != nil || string(data) != want {
		t.Errorf("key = %q, %v, list = %q, %v, want a drawn key and %q", key, keyErr, data, err, want)
	}
}

// The host process keeps the list current as values come and go in the secrets file.
func TestServeKeepsTheFilledSecretsCurrent(t *testing.T) {
	p := aKeyedPlace(t)
	path, store := aSecretsStore(t)
	bindSecrets(t, p, fixture.Secret, fixture.NewSecret)
	serving(t, p)

	_, _ = store.Set(fixture.NewSecret, fixture.SecretValue)
	added := store.Save(path)
	afterAdd := filledSoon(p, listed(fixture.Secret, fixture.NewSecret))
	store.Remove(fixture.Secret)
	removed := store.Save(path)
	afterRm := filledSoon(p, listed(fixture.NewSecret))

	// Require the stored value listed and the removed one gone
	if added != nil || removed != nil || afterAdd != listed(fixture.Secret, fixture.NewSecret) || afterRm != listed(fixture.NewSecret) {
		t.Errorf("Save = %v, %v, list after add %q, after rm %q, want both names then %s alone", added, removed, afterAdd, afterRm, fixture.NewSecret)
	}
}

// The host process keeps the list current as the home's allowlist binds secrets or lets them go.
func TestServeFollowsTheAllowlistsBindings(t *testing.T) {
	p := aKeyedPlace(t)
	_, _ = aSecretsStore(t)
	bindSecrets(t, p, fixture.Secret)
	serving(t, p)

	bindSecrets(t, p, fixture.Secret, fixture.OtherSecret)
	afterBind := filledSoon(p, listed(fixture.Secret, fixture.OtherSecret))
	bindSecrets(t, p, fixture.OtherSecret)
	afterUnbind := filledSoon(p, listed(fixture.OtherSecret))

	// Require the newly bound secret listed and the let-go one gone
	if afterBind != listed(fixture.Secret, fixture.OtherSecret) || afterUnbind != listed(fixture.OtherSecret) {
		t.Errorf("list after binding %q, after letting go %q, want both names then %s alone", afterBind, afterUnbind, fixture.OtherSecret)
	}
}

// servingLogged runs the host process for the place until the test ends, waiting for it to answer, and hands back its
// log.
func servingLogged(t *testing.T, p hostd.Place) *lockedBuffer {
	t.Helper()
	log := &lockedBuffer{}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	t.Cleanup(func() {
		cancel()
		<-done
	})
	go func() {
		defer close(done)
		_ = hostd.Serve(ctx, p, hostd.ServeOptions{Version: fixture.Version, Log: slog.New(slog.NewJSONHandler(log, nil))})
	}()
	_ = answering(t, p)
	return log
}

// An allowlist that fails to read empties the list, and the log says the list is empty now.
func TestServeEmptiesTheListOfAnUnreadableAllowlist(t *testing.T) {
	p := aPlace(t)
	_, _ = aSecretsStore(t)
	// Stop when the broken allowlist stays unwritten
	if err := os.WriteFile(filepath.Join(p.Home, config.File), []byte("{"), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	log := servingLogged(t, p)

	data, err := os.ReadFile(filepath.Join(p.Home, secrets.FilledFile))
	// Require an empty list and a log line that names it empty
	if err != nil || len(data) != 0 || !strings.Contains(log.String(), "the list of filled secrets is empty") {
		t.Errorf("list = %q, %v, log = %s, want an empty list and a line naming it empty", data, err, log.String())
	}
}

// A secrets folder that refuses a watch tells the user to restart the host process, so the list follows changes again.
func TestServeAsksForARestartWhereTheWatchFails(t *testing.T) {
	p := aPlace(t)
	blocker := filepath.Join(sockettest.Dir(t), "file")
	// Stop when the file that blocks the secrets folder stays unwritten
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Setenv("O3S_SECRETS_DIR", filepath.Join(blocker, "secrets"))

	log := servingLogged(t, p)

	asks := false
	// Look for an error line that asks for a restart of the host process
	for line := range strings.Lines(log.String()) {
		asks = asks || strings.Contains(line, `"level":"ERROR"`) && strings.Contains(line, "restart the host process")
	}
	// Require an error line that asks for a restart of the host process
	if !asks {
		t.Errorf("log = %s, want an error that asks to restart the host process", log.String())
	}
}

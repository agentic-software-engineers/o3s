//go:build unix

package hostd_test

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
)

// aSecretsStore hands a test the secrets file the host process reads, holding a value for one name and none for
// another, with the store it holds.
func aSecretsStore(t *testing.T) (string, secrets.Store) {
	t.Helper()
	dir := sockettest.Dir(t)
	t.Setenv("O3S_SECRETS_DIR", dir)
	path := filepath.Join(dir, secrets.File)
	// Stop when the secrets file stays unwritten
	if err := os.WriteFile(path, []byte(fixture.Secret+"="+fixture.SecretValue+"\n"+fixture.NewSecret+"=\n"), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	store, err := secrets.Load(path)
	// Stop when the secrets file stays unread
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return path, store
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

// The host process names the secrets that hold a value beside the home's allowlist before it answers, so the cage
// finds the list as it starts.
func TestServeListsTheFilledSecretsBeforeItAnswers(t *testing.T) {
	p := aPlace(t)
	_, _ = aSecretsStore(t)

	serving(t, p)

	data, err := os.ReadFile(filepath.Join(p.Home, secrets.FilledFile))
	// Require the name that holds a value alone
	if err != nil || string(data) != fixture.Secret+"\n" {
		t.Errorf("list = %q, %v, want %q", data, err, fixture.Secret+"\n")
	}
}

// The host process keeps the list current as values come and go in the secrets file.
func TestServeKeepsTheFilledSecretsCurrent(t *testing.T) {
	p := aPlace(t)
	path, store := aSecretsStore(t)
	serving(t, p)

	_, _ = store.Set(fixture.OtherSecret, fixture.SecretValue)
	added := store.Save(path)
	afterAdd := filledSoon(p, fixture.Secret+"\n"+fixture.OtherSecret+"\n")
	store.Remove(fixture.Secret)
	removed := store.Save(path)
	afterRm := filledSoon(p, fixture.OtherSecret+"\n")

	// Require the stored value listed and the removed one gone
	if added != nil || removed != nil || afterAdd != fixture.Secret+"\n"+fixture.OtherSecret+"\n" || afterRm != fixture.OtherSecret+"\n" {
		t.Errorf("Save = %v, %v, list after add %q, after rm %q, want both names then %s alone", added, removed, afterAdd, afterRm, fixture.OtherSecret)
	}
}

package service

import (
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/grants"
)

// A fresh snapshot reaches the one that follows the view before any lookup sees it, so the grants follow a sign-in's
// mode before a request finds the sign-in.
func TestLiveTellsItsFollowerBeforeItHandsOutTheSnapshot(t *testing.T) {
	dir := t.TempDir()
	_ = (&config.Config{}).Save(dir)
	l := NewLive(Files{Config: filepath.Join(dir, config.File), Secrets: filepath.Join(dir, "secrets.env"), Grants: filepath.Join(dir, "state", grants.File)}, slog.New(slog.DiscardHandler))
	var seen []int
	l.follow(func(*Snapshot) { seen = append(seen, len(l.latest().SignIns(config.Run))) })
	c := config.Config{OAuth: []config.OAuth{{Name: fixture.SignIn, Token: fixture.TokenEndpoint, NeededBy: []string{"user"}}}}
	// Stop when the settings stay unwritten
	if err := c.Save(dir); err != nil {
		t.Fatalf("Setup: Save = %v", err)
	}

	got := len(l.latest().SignIns(config.Run))

	// Require the follower to see no sign-in at either look, and the lookup after it the new one
	if len(seen) != 2 || seen[0] != 0 || seen[1] != 0 || got != 1 {
		t.Errorf("follower saw %v sign-ins, the lookup %d", seen, got)
	}
}

// A follower that panics leaves the view to take the fresh snapshot again at the next lookup, which hands it out once
// the follower takes it.
func TestLiveTakesTheSnapshotAgainAfterItsFollowerPanics(t *testing.T) {
	dir := t.TempDir()
	_ = (&config.Config{}).Save(dir)
	l := NewLive(Files{Config: filepath.Join(dir, config.File), Secrets: filepath.Join(dir, "secrets.env"), Grants: filepath.Join(dir, "state", grants.File)}, slog.New(slog.DiscardHandler))
	calls := 0
	l.follow(func(*Snapshot) {
		calls++
		// Panic at the first fresh snapshot alone
		if calls == 2 {
			panic("follower fails")
		}
	})
	c := config.Config{OAuth: []config.OAuth{{Name: fixture.SignIn, Token: fixture.TokenEndpoint, NeededBy: []string{"user"}}}}
	// Stop when the settings stay unwritten
	if err := c.Save(dir); err != nil {
		t.Fatalf("Setup: Save = %v", err)
	}
	func() {
		defer func() { _ = recover() }()
		l.latest()
	}()

	got := len(l.latest().SignIns(config.Run))

	// Require the follower asked again and the new sign-in handed out
	if calls != 3 || got != 1 {
		t.Errorf("follower called %d times, the lookup saw %d sign-ins", calls, got)
	}
}

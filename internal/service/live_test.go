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

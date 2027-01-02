package hostd_test

import (
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
)

// A process that holds no policy turns a question about the access away.
func TestControlWithoutAPolicyTurnsTheAccessAway(t *testing.T) {
	p := aPlace(t)
	controlled(t, p, hostd.Info{Version: fixture.Version})

	_, err := hostd.GetAccess(t.Context(), p.Control())

	// Require the question turned away
	if err == nil {
		t.Error("GetAccess without a policy = nil, want an error")
	}
}

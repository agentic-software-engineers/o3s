package proxy

import (
	"context"
	"errors"
	"net"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// A dial that carries no decision of the policy is refused before it leaves the proxy, even to a host the allowlist
// holds.
func TestReachRefusesADialNoDecisionLetThrough(t *testing.T) {
	var dials atomic.Int32
	p := New(Options{
		Policy: (&config.Config{Hosts: []config.Host{{Name: fixture.Host, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}}}}).In(config.Run),
		Dial: func(context.Context, string, string) (net.Conn, error) {
			dials.Add(1)
			return nil, errors.New("dialed")
		},
		Resolver: outwardResolver{},
	})
	t.Cleanup(func() { _ = p.Close() })

	_, err := p.reach(t.Context(), "tcp", net.JoinHostPort(fixture.Host, strconv.Itoa(fixture.Port)))

	// Require a refusal before any dial
	if err == nil || dials.Load() != 0 {
		t.Errorf("reach without a decision = %v with %d dials, want a refusal and none", err, dials.Load())
	}
}

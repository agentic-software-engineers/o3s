package proxy

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/certtest"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/grants"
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

// A sign-in's refresh reaches its token endpoint by the endpoint's own entry, whichever entry the request that calls
// for it came through, and is refused where no entry lets the endpoint through.
func TestRefresherDecidesForTheTokenEndpoint(t *testing.T) {
	listed := config.Host{Name: fixture.PrivateAddress, Ports: []int{signInPort}, NeededBy: config.NeededBy{Run: []string{"user"}}}
	tests := map[string]struct {
		hosts []config.Host
		dials int32
	}{
		"listed":   {hosts: []config.Host{listed}, dials: 1},
		"unlisted": {dials: 0},
	}
	// Refresh under each allowlist on its own
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			var dials atomic.Int32
			ca, _ := certtest.CA(t)
			keep, err := grants.Open(filepath.Join(t.TempDir(), grants.File), time.Now)
			// Stop when the keep fails to open
			if err != nil {
				t.Fatalf("Setup: %v", err)
			}
			p := New(Options{
				Policy: (&config.Config{Hosts: tt.hosts}).In(config.Run),
				CA:     &ca,
				Grants: keep,
				Dial: func(context.Context, string, string) (net.Conn, error) {
					dials.Add(1)
					return nil, errors.New("dialed")
				},
				Resolver: outwardResolver{},
				SignIns: func() []SignIn {
					return []SignIn{{Name: fixture.SignIn, Token: "https://" + fixture.PrivateAddress + "/oauth/token"}}
				},
			})
			t.Cleanup(func() { _ = p.Close() })
			// The request that calls for the refresh came through the entry of a name, which leaves the private address shut
			ctx := context.WithValue(t.Context(), decidedKey{}, fixture.Host)

			_, err = p.refresher(fixture.SignIn)(ctx, grants.Exchange{}, fixture.RefreshToken)

			// Require the dial the endpoint's own entry calls for, and a refusal where none lets it through
			if dials.Load() != tt.dials || (tt.dials == 0 && !errors.Is(err, errUndecided)) {
				t.Errorf("refresh = %v with %d dials, want %d", err, dials.Load(), tt.dials)
			}
		})
	}
}

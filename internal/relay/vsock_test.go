package relay_test

import (
	"errors"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// Each service has a vsock port of its own, above the ports only a privileged process may take.
func TestVsockPortGivesEachServiceItsOwnPort(t *testing.T) {
	taken := map[uint32]relay.Service{}

	// Look up the port of every service
	for _, s := range []relay.Service{relay.Agent, relay.BuildDNS, relay.BuildProxy, relay.DNS, relay.Job, relay.JobDNS, relay.JobProxy, relay.Proxy, relay.Ready, relay.SSH} {
		port, err := relay.VsockPort(s)

		// Report a service that lacks a port, a privileged port, or a port another service holds
		if other, ok := taken[port]; err != nil || port <= 1024 || ok {
			t.Errorf("VsockPort(%s) = %d, %v, want a port of its own above 1024 (taken by %q)", s, port, err, other)
		}
		taken[port] = s
	}
}

// A service outside the relay's set is refused a vsock port.
func TestVsockPortRefusesAnUnknownService(t *testing.T) {
	_, err := relay.VsockPort(relay.Service(fixture.AbsentName))

	// Require the refusal to name the unknown service
	if !errors.Is(err, relay.ErrUnknownService) {
		t.Errorf("VsockPort(%s) = %v, want ErrUnknownService", fixture.AbsentName, err)
	}
}

package relay_test

import (
	"errors"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// A transport whose VM runs nowhere the host can address listens and connects nowhere, every partition left unbound.
func TestVsockHostWithoutAVMReachesNothing(t *testing.T) {
	v := relay.VsockHost{}

	l, listenErr := v.Listen(relay.Ready)
	_, connectErr := v.Connect(t.Context(), relay.SSHPort)

	// Require both turned away for the missing VM
	if !errors.Is(listenErr, relay.ErrNoVM) || !errors.Is(connectErr, relay.ErrNoVM) {
		// Close a listener the transport opened all the same
		if l != nil {
			_ = l.Close()
		}
		t.Errorf("Listen() = %v, Connect() = %v, want %v", listenErr, connectErr, relay.ErrNoVM)
	}
}

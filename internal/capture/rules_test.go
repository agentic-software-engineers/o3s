package capture_test

import (
	"testing"

	"github.com/charmbracelet/x/exp/golden"

	"github.com/agentic-software-engineers/o3s/internal/capture"
)

// The capture's table sends every TCP flow and UDP flow to its listeners and every DNS query to its server, apart from
// what stays inside the namespace, and replaces itself whole.
func TestTheRulesCaptureTCPUDPAndDNS(t *testing.T) {
	rules := capture.Rules()

	golden.RequireEqual(t, rules)
}

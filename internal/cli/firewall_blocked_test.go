package cli

import (
	"bytes"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/blocked"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// Piped, the firewall lists the names it refused below its other tables, each with how often and when it was last
// refused, and points at the command that allows them.
func TestThePipedFirewallListsTheNamesItRefused(t *testing.T) {
	var out bytes.Buffer
	names := []blocked.Name{
		{Name: fixture.RefusedName, Attempts: 3, LastSeen: fixture.Now.Add(-2 * time.Hour)},
		{Name: fixture.NewHost, Attempts: 1, LastSeen: fixture.Now.Add(-3 * 24 * time.Hour)},
	}

	err := writeBlocked(&out, names, fixture.Now)

	// Require the table of refused names after a blank line
	want := "\n" +
		"NAME             ATTEMPTS  LAST SEEN\n" +
		"blocked.example  3         2h ago\n" +
		"new.example.net  1         3d ago\n"
	if diff := cmp.Diff(want, out.String()); err != nil || diff != "" {
		t.Errorf("writeBlocked() = %v, (-want +got):\n%s", err, diff)
	}
}

// Piped, a firewall that refused nothing yet writes no table of refused names.
func TestThePipedFirewallLeavesOutAnEmptyTableOfRefusedNames(t *testing.T) {
	var out bytes.Buffer

	err := writeBlocked(&out, nil, fixture.Now)

	// Require nothing written
	if err != nil || out.Len() != 0 {
		t.Errorf("writeBlocked() = %v, wrote %q, want nothing", err, out.String())
	}
}

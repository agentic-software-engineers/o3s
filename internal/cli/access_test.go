package cli

import (
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/access"
	"github.com/agentic-software-engineers/o3s/internal/blocked"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// The access writes every section of what the cage can reach and hold as a table of its own under its labels: the
// hosts, the sign-ins, the secrets, the keys, the blocked names, what this machine hands the cage and the features
// that widen it.
func TestTheAccessWritesEverySection(t *testing.T) {
	a := access.Access{
		Reach:       []access.Reach{{Phase: config.Run, Host: fixture.Host, Ports: []int{fixture.Port}}},
		SignIns:     []access.SignIn{{Name: fixture.SignIn, StandIns: true}},
		Secrets:     []access.Secret{{Name: fixture.Secret}},
		Keys:        []access.Key{{Name: fixture.Key, Kind: config.KeySSH}},
		Blocked:     []blocked.Name{{Name: fixture.RefusedName, Attempts: 3, LastSeen: fixture.Now}},
		FromMachine: []access.Forward{{What: fixture.HomeDir, Mode: access.ReadOnly, Via: access.Engine}},
		Widen:       []access.Widening{{Feature: fixture.Feature, Privileged: true}},
	}
	var b strings.Builder

	err := writeAccess(&b, a, fixture.Now)

	// Require every section under its first label, each with its row
	for _, want := range [][2]string{{"HOST", fixture.Host}, {"SIGN-IN", fixture.SignIn}, {"SECRET", fixture.Secret}, {"KEY", fixture.Key}, {"BLOCKED", fixture.RefusedName}, {"FROM THIS MACHINE", fixture.HomeDir}, {"FEATURE", fixture.Feature}} {
		// Report a section that lacks its labels or its row
		if i := strings.Index(b.String(), "\n"+want[0]); err != nil || (i < 0 && !strings.HasPrefix(b.String(), want[0])) || !strings.Contains(b.String(), want[1]) {
			t.Errorf("writeAccess() = %v, lacks %s with %s:\n%s", err, want[0], want[1], b.String())
		}
	}
}

// What this machine hands a cage whose engine gives no answer shows as unknown, rather than as nothing.
func TestTheAccessNamesUnreadMountsUnknown(t *testing.T) {
	var b strings.Builder

	err := writeAccess(&b, access.Access{}, fixture.Now)

	// Require the section under its label with the unknown row
	if i := strings.Index(b.String(), "FROM THIS MACHINE"); err != nil || i < 0 || !strings.Contains(b.String()[i:], "unknown") {
		t.Errorf("writeAccess() = %v, lacks what this machine hands the cage as unknown:\n%s", err, b.String())
	}
}

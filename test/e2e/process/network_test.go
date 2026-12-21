//go:build e2e

package process_test

import (
	"testing"

	"github.com/agentic-software-engineers/o3s/test/stacktest"
)

// processHome is the test's home as the network cases reach it, its cage on the machine itself.
type processHome struct {
	dir, cage string
}

// Kind names the home that runs its cage on the machine itself.
func (processHome) Kind() stacktest.Homes {
	return stacktest.ProcessHome
}

// O3s runs o3s in the home's folder, with the input on its stdin.
func (h processHome) O3s(t *testing.T, in string, args ...string) (string, error) {
	t.Helper()
	return stacktest.O3sInReading(t, h.dir, in, args...)
}

// InCage runs the script in the cage as its user.
func (h processHome) InCage(t *testing.T, script string) (string, error) {
	t.Helper()
	return stacktest.ContainerExecAs(t, h.cage, "ubuntu", "sh", "-c", script)
}

// InBuild stops the case, since the host process leaves this home's builds to the machine's own network.
func (processHome) InBuild(t *testing.T, _ string) (string, error) {
	t.Helper()
	t.Fatalf("the process home captures no build, so no case that names it runs one")
	return "", nil
}

// The cage keeps its way out on the process home as on every home: listed hosts reached, refusals, hosts with a time
// limit and SSH.
func TestTheCageKeepsItsWayOut(t *testing.T) {
	dir := stacktest.Home(t)
	raised, err := stacktest.DevcontainerUp(t)
	// Stop when the stack fails to come up
	if err != nil {
		t.Fatalf("Setup: DevcontainerUp() = %v, want the stack raised", err)
	}

	stacktest.TheNetworkCases(t, processHome{dir: dir, cage: raised.ContainerID})
}

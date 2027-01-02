//go:build linux || darwin

package sshagent_test

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/sshagent"
)

// relayTo names the socket the test binary relays to when it runs as the Windows PowerShell of a test.
const relayTo = "O3S_TEST_RELAY_TO"

// TestMain runs the binary as a relay between its own input and output and an agent's socket, the way Windows
// PowerShell relays an agent pipe, where a test asks for one, and runs the tests otherwise.
func TestMain(m *testing.M) {
	// Relay where a test started the binary as its relay
	if sock := os.Getenv(relayTo); sock != "" {
		os.Exit(relay(sock))
	}
	os.Exit(m.Run())
}

// relay copies between the binary's input and output and the socket until either side ends.
func relay(sock string) int {
	var d net.Dialer
	c, err := d.DialContext(context.Background(), "unix", sock)
	// Exit the way a relay exits that reaches no agent
	if err != nil {
		return 1
	}
	done := make(chan struct{}, 2)
	// Carry each direction until it ends
	go func() { _, _ = io.Copy(c, os.Stdin); done <- struct{}{} }()
	go func() { _, _ = io.Copy(os.Stdout, c); done <- struct{}{} }()
	<-done
	return 0
}

// aRelay stands the test binary in as Windows PowerShell, relaying to the socket.
func aRelay(t *testing.T, sock string) string {
	t.Helper()
	exe, err := os.Executable()
	// Stop where the test binary stays unnamed
	if err != nil {
		t.Fatalf("Setup: os.Executable() = %v", err)
	}
	relay := filepath.Join(t.TempDir(), sshagent.Relay)
	// Stop where the stand-in fails to link
	if err := os.Symlink(exe, relay); err != nil {
		t.Fatalf("Setup: link the relay: %v", err)
	}
	t.Setenv(relayTo, sock)
	return relay
}

// The Windows agent a WSL shell reports lists its keys through the relay, so the cage signs with a key the Windows
// side holds.
func TestAWindowsAgentListsThroughItsRelay(t *testing.T) {
	user := aUserAgent(t)
	a := sshagent.NewAgents("")
	// Stop when the pipe is turned away
	if err := a.ReportPipe(sshagent.WindowsPipe, aRelay(t, user.sock)); err != nil {
		t.Fatalf("Setup: ReportPipe() = %v", err)
	}

	got := a.Fingerprints(t.Context())

	// Require the key of the Windows agent
	if !got[user.fingerprint] {
		t.Errorf("Fingerprints() = %v, want %s", got, user.fingerprint)
	}
}

// A Windows agent whose relay reaches no agent is passed over, and the agents the host reaches still answer.
func TestAWindowsAgentOutOfReachIsPassedOver(t *testing.T) {
	user := aUserAgent(t)
	a := sshagent.NewAgents(user.sock)
	// Stop when the pipe is turned away
	if err := a.ReportPipe(sshagent.WindowsPipe, aRelay(t, filepath.Join(t.TempDir(), "gone.sock"))); err != nil {
		t.Fatalf("Setup: ReportPipe() = %v", err)
	}

	got := a.Fingerprints(t.Context())

	// Require the key of the agent on the host alone
	if len(got) != 1 || !got[user.fingerprint] {
		t.Errorf("Fingerprints() = %v, want %s alone", got, user.fingerprint)
	}
}

// A pipe or a relay o3s starts none of is turned away, so a report can point the host at Windows' agent pipes and
// Windows PowerShell alone.
func TestAPipeReportOutsideTheRelayIsTurnedAway(t *testing.T) {
	relay := aRelay(t, filepath.Join(t.TempDir(), "agent.sock"))
	other := filepath.Join(t.TempDir(), "cmd.exe")
	_ = os.WriteFile(other, []byte(fixture.Reply), 0o600)
	for name, report := range map[string][2]string{
		"a remote pipe":    {`\\` + fixture.Host + `\pipe\openssh-ssh-agent`, relay},
		"a file":           {fixture.LogFile, relay},
		"another program":  {sshagent.WindowsPipe, other},
		"a relative relay": {sshagent.WindowsPipe, sshagent.Relay},
	} {
		t.Run(name, func(t *testing.T) {
			err := sshagent.NewAgents("").ReportPipe(report[0], report[1])

			// Require the report turned away
			if !errors.Is(err, sshagent.ErrNotAPipe) {
				t.Errorf("ReportPipe(%q, %q) = %v, want ErrNotAPipe", report[0], report[1], err)
			}
		})
	}
}

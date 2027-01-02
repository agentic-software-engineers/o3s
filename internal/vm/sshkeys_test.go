//go:build linux || darwin || windows

package vm

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
)

// Each VM gets a key of its own for its user, which the host keeps for itself, and a host key the host pins before
// the VM first boots.
func TestKeysPinTheGuestBeforeItsFirstBoot(t *testing.T) {
	dir := filepath.Join(t.TempDir(), fixture.VMName)
	k, err := newSSHKeys()
	// Stop when the keys fail to appear
	if err != nil {
		t.Fatalf("newSSHKeys() = %v", err)
	}

	err = writeSSHKeys(dir, fixture.VMName, k)

	private, _ := os.ReadFile(filepath.Join(dir, sshFolder, userKeyFile))
	signer, parseErr := ssh.ParsePrivateKey(private)
	info, _ := os.Stat(filepath.Join(dir, sshFolder, userKeyFile))
	// Require the user's key matching the key the guest accepts, kept to its owner where the system knows modes
	if err != nil || parseErr != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 || string(ssh.MarshalAuthorizedKey(signer.PublicKey())) != k.userPublic+"\n" {
		t.Errorf("user key = %v, %v, mode %v, want a private key for %q kept to its owner", err, parseErr, info.Mode().Perm(), k.userPublic)
	}
	known, _ := os.ReadFile(filepath.Join(dir, sshFolder, knownHostsFile))
	// Require the host key pinned under the VM's name
	if string(known) != fixture.VMName+" "+k.hostPublic+"\n" {
		t.Errorf("known hosts = %q, want the host key under %s", known, fixture.VMName)
	}
	host, hostErr := ssh.ParsePrivateKey([]byte(k.hostPrivate))
	// Require the guest's host key to match the one pinned
	if hostErr != nil || strings.TrimSpace(string(ssh.MarshalAuthorizedKey(host.PublicKey()))) != k.hostPublic {
		t.Errorf("host key = %v, want the private half of %q", hostErr, k.hostPublic)
	}
}

// A VM's SSH entry reaches the guest's user through this o3s, which carries SSH's connection, with the pinned key alone.
func TestSSHConfigReachesTheGuestThroughO3s(t *testing.T) {
	dir := filepath.Join(t.TempDir(), fixture.VMName)

	err := writeSSHConfig(dir, fixture.VMName, fixture.LogFile)

	data, _ := os.ReadFile(filepath.Join(dir, sshFolder, sshConfigFile))
	want := []string{
		"Host " + fixture.VMName + "\n",
		"  User " + guestUser + "\n",
		"  IdentityFile \"" + filepath.ToSlash(filepath.Join(dir, sshFolder, userKeyFile)) + "\"\n",
		"  StrictHostKeyChecking yes\n",
		"  UserKnownHostsFile \"" + filepath.ToSlash(filepath.Join(dir, sshFolder, knownHostsFile)) + "\"\n",
		"  HostKeyAlias " + fixture.VMName + "\n",
		"  ProxyCommand \"" + fixture.LogFile + "\" ssh-proxy " + fixture.VMName + "\n",
	}
	// Require every line that reaches and pins the guest
	for _, line := range want {
		// Report a line the entry lacks
		if err != nil || !strings.Contains(string(data), line) {
			t.Errorf("writeSSHConfig() = %v, entry:\n%s\nwant %q", err, data, line)
		}
	}
}

// A command for the guest runs through the VM's own SSH entry, each word kept whole, with a terminal where the caller
// has one.
func TestSSHArgsKeepEachWordWhole(t *testing.T) {
	dir := filepath.Join(fixture.HomeDir, fixture.VMName)

	got := sshArgs(dir, fixture.VMName, false, []string{"printf", "%s", fixture.Message + "'s"})

	want := []string{"-F", filepath.Join(dir, sshFolder, sshConfigFile), "-T", fixture.VMName, "--", "'printf'", "'%s'", `'` + fixture.Message + `'\''s'`}
	// Require the entry, a plain session, and every word quoted for the guest's shell
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("sshArgs() = %q, want %q", got, want)
	}
	// Require a terminal where the caller has one
	if got := sshArgs(dir, fixture.VMName, true, nil); got[2] != "-t" {
		t.Errorf("sshArgs() with a terminal = %q, want -t", got)
	}
}

// aReadyListener listens where a starting VM tells the host it is up.
func aReadyListener(t *testing.T) (net.Listener, string) {
	t.Helper()
	path := filepath.Join(sockettest.Dir(t), "ready.sock")
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", path)
	// Stop when the socket fails to appear
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l, path
}

// say sends lines to the ready socket, one connection each.
func say(t *testing.T, path string, lines ...string) {
	t.Helper()
	// Send every line on a connection of its own
	for _, line := range lines {
		c, err := (&net.Dialer{}).DialContext(t.Context(), "unix", path)
		// Stop when the socket is out of reach
		if err != nil {
			t.Errorf("dial the ready socket: %v", err)
			return
		}
		_, _ = c.Write([]byte(line + "\n"))
		_ = c.Close()
	}
}

// A starting VM counts as up once its ready line arrives, other lines before it aside.
func TestAwaitReadyTakesTheReadyLine(t *testing.T) {
	l, path := aReadyListener(t)
	go say(t, path, fixture.Message, "ready")

	err := awaitReady(t.Context(), l, make(chan struct{}), endedTooSoon, time.Minute)

	// Require the VM counted as up
	if err != nil {
		t.Errorf("awaitReady() = %v, want the VM up", err)
	}
}

// errEnded is the reason a VM in a test gives for its end.
var errEnded = errors.New("the VM ended")

// endedTooSoon names the end of a VM in a test.
func endedTooSoon() error { return errEnded }

// A VM that ends before it is up ends the wait with the VM's own reason.
func TestAwaitReadyEndsWithTheVM(t *testing.T) {
	l, _ := aReadyListener(t)
	ended := make(chan struct{})
	close(ended)

	err := awaitReady(t.Context(), l, ended, endedTooSoon, time.Minute)

	var failed notUp
	// Require the VM's reason, marked as a guest that failed to come up rather than a slow one
	if !errors.Is(err, errEnded) || !errors.As(err, &failed) || failed.slow {
		t.Errorf("awaitReady() = %v, want %v from a guest that failed to come up", err, errEnded)
	}
}

// A VM that stays silent ends the wait once its time runs out.
func TestAwaitReadyEndsWhenTheTimeRunsOut(t *testing.T) {
	l, _ := aReadyListener(t)

	err := awaitReady(t.Context(), l, make(chan struct{}), endedTooSoon, time.Millisecond)

	var failed notUp
	// Require the wait to end in a failure of a guest that was slow to come up
	if !errors.As(err, &failed) || !failed.slow {
		t.Errorf("awaitReady() = %v, want the time run out on a guest that failed to come up", err)
	}
}

// The wait for a starting VM keeps half again the slowest healthy boot measured as its margin, so a slow boot into a
// swapped root gets ready within it and keeps its trial.
func TestTheReadyWaitOutlastsTheSlowestBootByHalf(t *testing.T) {
	// Require the margin over the slowest boot
	if readyTimeout < slowestBoot*3/2 {
		t.Errorf("readyTimeout = %v, want at least %v, half again the slowest boot %v", readyTimeout, slowestBoot*3/2, slowestBoot)
	}
	// Require whole minutes, so the wait reads as the rounded bound it is
	if readyTimeout%time.Minute != 0 {
		t.Errorf("readyTimeout = %v, want whole minutes", readyTimeout)
	}
	// Require the rounding to add less than a minute
	if readyTimeout-slowestBoot*3/2 >= time.Minute {
		t.Errorf("readyTimeout = %v, want within a minute of %v", readyTimeout, slowestBoot*3/2)
	}
}

// A ready line that comes late, yet within the wait, counts the VM as up, the way a slow boot that is healthy does.
func TestAwaitReadyWaitsOutASlowBoot(t *testing.T) {
	l, path := aReadyListener(t)
	go func() {
		time.Sleep(100 * time.Millisecond)
		say(t, path, "ready")
	}()

	err := awaitReady(t.Context(), l, make(chan struct{}), endedTooSoon, time.Minute)

	// Require the VM counted as up
	if err != nil {
		t.Errorf("awaitReady() = %v, want the slow VM up", err)
	}
}

// A start the caller ends leaves the guest unjudged.
func TestAwaitReadyLeavesAStartTheCallerEndsUnjudged(t *testing.T) {
	l, _ := aReadyListener(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := awaitReady(ctx, l, make(chan struct{}), endedTooSoon, time.Minute)

	// Require a failure that names no guest as failed
	if err == nil || errors.As(err, new(notUp)) {
		t.Errorf("awaitReady() = %v, want the caller's end without a judgement of the guest", err)
	}
}

//go:build unix

package sshagent_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"slices"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/agentic-software-engineers/o3s/internal/approval"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// loginKey binds the fixture's key to its host alone.
var loginKey = []config.Key{{Name: fixture.Key, Kind: config.KeySSH, Destinations: []string{fixture.SSHHost}}}

// signingKey binds the fixture's key to commit signing alone.
var signingKey = []config.Key{{Name: fixture.Key, Kind: config.KeySSH, Namespaces: []string{fixture.Namespace}}}

// A login from the cage to a bound host with an open window goes through without asking, and logs one allowed line.
func TestALoginThroughAnOpenWindowGoesThrough(t *testing.T) {
	user := aUserAgent(t)
	server := anSSHServer(t, user.pub)
	hosts := knownHosts(t, fixture.SSHHost, server)
	cage := aCageAgent(t, user, loginKey, status.Denied, hosts)
	cage.windows.Open(approval.Window{Key: fixture.Key, Destination: fixture.SSHHost}, time.Now().Add(time.Hour))

	err := login(t, cage, server, fixture.SSHHost, hosts)

	// Require the login through, unasked, with its line
	if err != nil || len(cage.asker.requests()) != 0 {
		t.Fatalf("login = %v, asked %v, want through and unasked", err, cage.asker.requests())
	}
	want := "SSH:LOGIN ALLOWED " + fixture.Key + " to " + fixture.SSHUser + "@" + fixture.SSHHost + " [rule:window]"
	// Require one allowed line for the login
	if !slices.Contains(cage.lines(), want) {
		t.Errorf("lines = %q, want %q among them", cage.lines(), want)
	}
}

// A login without a window asks the user for one, an hour toward the host, and the window it opens lets the next
// login through unasked.
func TestALoginAsksOnceForItsWindow(t *testing.T) {
	user := aUserAgent(t)
	server := anSSHServer(t, user.pub)
	hosts := knownHosts(t, fixture.SSHHost, server)
	cage := aCageAgent(t, user, loginKey, status.Allowed, hosts)

	first := login(t, cage, server, fixture.SSHHost, hosts)
	second := login(t, cage, server, fixture.SSHHost, hosts)

	// Stop when either login is turned away
	if first != nil || second != nil {
		t.Fatalf("logins = %v, %v, want both through", first, second)
	}
	want := []approval.Request{{Window: &approval.Window{Key: fixture.Key, Destination: fixture.SSHHost}, For: time.Hour}}
	// Require one ask, for an hour toward the host
	if got := cage.asker.requests(); len(got) != 1 || *got[0].Window != *want[0].Window || got[0].For != want[0].For {
		t.Errorf("asked %v, want one window of an hour toward %s", got, fixture.SSHHost)
	}
}

// A login whose window the user denies is turned away, and logged as closed.
func TestALoginTheUserDeniesIsTurnedAway(t *testing.T) {
	user := aUserAgent(t)
	server := anSSHServer(t, user.pub)
	hosts := knownHosts(t, fixture.SSHHost, server)
	cage := aCageAgent(t, user, loginKey, status.Denied, hosts)

	err := login(t, cage, server, fixture.SSHHost, hosts)

	want := "SSH:LOGIN DENIED " + fixture.Key + " to " + fixture.SSHUser + "@" + fixture.SSHHost + " [rule:closed]"
	// Require the login turned away with its line
	if err == nil || !slices.Contains(cage.lines(), want) {
		t.Errorf("login = %v, lines %q, want it turned away with %q", err, cage.lines(), want)
	}
}

// A login to a host whose key the files list under a name outside the key's destinations is turned away unasked.
func TestALoginElsewhereIsTurnedAwayUnasked(t *testing.T) {
	user := aUserAgent(t)
	server := anSSHServer(t, user.pub)
	hosts := knownHosts(t, fixture.OtherSSHHost, server)
	cage := aCageAgent(t, user, loginKey, status.Allowed, hosts)

	err := login(t, cage, server, fixture.OtherSSHHost, hosts)

	// Require the login turned away before anyone is asked
	if err == nil || len(cage.asker.requests()) != 0 {
		t.Errorf("login = %v, asked %v, want it turned away unasked", err, cage.asker.requests())
	}
}

// A rebase signs many commits on one approval: the first signature in the namespace asks for its window, and the rest
// sign through it.
func TestARebaseSignsOnOneApproval(t *testing.T) {
	needTools(t, "ssh-keygen")
	user := aUserAgent(t)
	cage := aCageAgent(t, user, signingKey, status.Allowed, "")

	// Sign three commits in a row
	for i := range 3 {
		// Stop at a signature turned away
		if err := sign(t, cage, user, fixture.Namespace); err != nil {
			t.Fatalf("signature %d = %v, want it signed", i, err)
		}
	}

	got := cage.asker.requests()
	// Require one ask, for the namespace
	if len(got) != 1 || *got[0].Window != (approval.Window{Key: fixture.Key, Namespace: fixture.Namespace}) {
		t.Errorf("asked %v, want one window in %s", got, fixture.Namespace)
	}
}

// A signature in a namespace outside the key's binding is turned away unasked, and logged with its namespace.
func TestASignatureElsewhereIsTurnedAway(t *testing.T) {
	user := aUserAgent(t)
	cage := aCageAgent(t, user, signingKey, status.Allowed, "")

	err := sign(t, cage, user, fixture.OtherNamespace)

	want := "SSH:SIGN DENIED " + fixture.Key + " in " + fixture.OtherNamespace + " [rule:elsewhere]"
	// Require the signature turned away, unasked, with its line
	if err == nil || len(cage.asker.requests()) != 0 || !slices.Contains(cage.lines(), want) {
		t.Errorf("sign = %v, asked %v, lines %q, want it turned away unasked with %q", err, cage.asker.requests(), cage.lines(), want)
	}
}

// A key the home binds nowhere stays out of the cage's list and signs nothing.
func TestAnUnboundKeyStaysOutOfTheCage(t *testing.T) {
	user := aUserAgent(t)
	cage := aCageAgent(t, user, []config.Key{{Name: fixture.Fingerprint, Kind: config.KeySSH, Namespaces: []string{fixture.Namespace}}}, status.Allowed, "")

	keys, err := cageClient(t, cage).List()
	signErr := sign(t, cage, user, fixture.Namespace)

	// Require an empty list and the signature turned away
	if err != nil || len(keys) != 0 || signErr == nil {
		t.Errorf("List() = %v, %v, sign = %v, want no keys and the signature turned away", keys, err, signErr)
	}
}

// An age key under the name of a key in the user's agent stays out of the cage, since the cage signs with SSH keys
// alone.
func TestAnAgeKeyStaysOutOfTheCage(t *testing.T) {
	user := aUserAgent(t)
	cage := aCageAgent(t, user, []config.Key{{Name: fixture.Key, Kind: config.KeyAge}}, status.Allowed, "")

	keys, err := cageClient(t, cage).List()
	signErr := sign(t, cage, user, fixture.Namespace)

	// Require an empty list and the signature turned away
	if err != nil || len(keys) != 0 || signErr == nil {
		t.Errorf("List() = %v, %v, sign = %v, want no keys and the signature turned away", keys, err, signErr)
	}
}

// The cage lists a key the home binds by its fingerprint, with its comment.
func TestTheCageListsAKeyBoundByItsFingerprint(t *testing.T) {
	user := aUserAgent(t)
	keys := []config.Key{{Name: ssh.FingerprintSHA256(user.pub), Kind: config.KeySSH, Namespaces: []string{fixture.Namespace}}}
	cage := aCageAgent(t, user, keys, status.Allowed, "")

	got, err := cageClient(t, cage).List()

	// Require the one key with its comment
	if err != nil || len(got) != 1 || got[0].Comment != fixture.Key {
		t.Errorf("List() = %v, %v, want the key with comment %s", got, err, fixture.Key)
	}
}

// A login on a connection the client never bound is turned away, as the agent cannot tell where it goes.
func TestALoginOnAnUnboundConnectionIsTurnedAway(t *testing.T) {
	user := aUserAgent(t)
	cage := aCageAgent(t, user, loginKey, status.Allowed, "")
	data := userauth(user.pub, []byte(fixture.Reply))

	_, err := cageClient(t, cage).Sign(user.pub, data)

	// Require the login turned away unasked
	if err == nil || len(cage.asker.requests()) != 0 {
		t.Errorf("Sign() = %v, asked %v, want it turned away unasked", err, cage.asker.requests())
	}
}

// A binding the host key never signed is turned away.
func TestABindingTheHostNeverSignedIsTurnedAway(t *testing.T) {
	user := aUserAgent(t)
	cage := aCageAgent(t, user, loginKey, status.Allowed, "")
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	host, _ := ssh.NewSignerFromKey(priv)
	id := []byte(fixture.Reply)
	c := cageClient(t, cage)

	forged := bindMsg(t, host, id, []byte("another session"), false)
	_, forgedErr := c.Extension("session-bind@openssh.com", forged)

	// Require the forged binding turned away
	if forgedErr == nil {
		t.Errorf("Extension(forged binding) = nil, want it turned away")
	}
}

// A login on a connection bound for carrying the agent on to another host is turned away, as the cage's agent serves
// logins from the cage alone.
func TestALoginOnAForwardedConnectionIsTurnedAway(t *testing.T) {
	user := aUserAgent(t)
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	host, _ := ssh.NewSignerFromKey(priv)
	hosts := knownHosts(t, fixture.SSHHost, sshServer{hostKey: host})
	cage := aCageAgent(t, user, loginKey, status.Allowed, hosts)
	id := []byte(fixture.Reply)
	c := cageClient(t, cage)
	// Stop when the binding is turned away
	if _, err := c.Extension("session-bind@openssh.com", bindMsg(t, host, id, id, true)); err != nil {
		t.Fatalf("Setup: Extension() = %v", err)
	}

	_, err := c.Sign(user.pub, userauth(user.pub, id))

	// Require the login turned away unasked
	if err == nil || len(cage.asker.requests()) != 0 {
		t.Errorf("Sign() = %v, asked %v, want it turned away unasked", err, cage.asker.requests())
	}
}

// A login on a connection bound to a listed host with an open window goes through, the binding naming where it goes.
func TestALoginOnABoundConnectionGoesThrough(t *testing.T) {
	user := aUserAgent(t)
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	host, _ := ssh.NewSignerFromKey(priv)
	hosts := knownHosts(t, fixture.SSHHost, sshServer{hostKey: host})
	cage := aCageAgent(t, user, loginKey, status.Denied, hosts)
	cage.windows.Open(approval.Window{Key: fixture.Key, Destination: fixture.SSHHost}, time.Now().Add(time.Hour))
	id := []byte(fixture.Reply)
	c := cageClient(t, cage)
	// Stop when the binding is turned away
	if _, err := c.Extension("session-bind@openssh.com", bindMsg(t, host, id, id, false)); err != nil {
		t.Fatalf("Setup: Extension() = %v", err)
	}

	sig, err := c.Sign(user.pub, userauth(user.pub, id))

	// Require a signature the key's public half verifies
	if err != nil || user.pub.Verify(userauth(user.pub, id), sig) != nil {
		t.Errorf("Sign() = %v, %v, want a valid signature", sig, err)
	}
}

// userauth is the data a public key login asks the key to sign in the session.
func userauth(key ssh.PublicKey, session []byte) []byte {
	return ssh.Marshal(struct {
		Session    []byte
		Type       byte
		User       string
		Service    string
		Method     string
		SigFollows bool
		Algo       string
		Key        []byte
	}{session, 50, fixture.SSHUser, "ssh-connection", "publickey", true, key.Type(), key.Marshal()})
}

// bindMsg is a session binding by the host key for the session, its signature made over signed.
func bindMsg(t *testing.T, host ssh.Signer, session, signed []byte, forwarding bool) []byte {
	t.Helper()
	sig, err := host.Sign(rand.Reader, signed)
	// Stop when the host key fails to sign
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return ssh.Marshal(struct {
		HostKey    []byte
		Session    []byte
		Signature  []byte
		Forwarding bool
	}{host.PublicKey().Marshal(), session, ssh.Marshal(sig), forwarding})
}

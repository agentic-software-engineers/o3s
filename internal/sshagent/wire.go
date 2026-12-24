package sshagent

import (
	"bytes"
	"errors"

	"golang.org/x/crypto/ssh"
)

// The names and codes of the OpenSSH agent protocol and the SSH messages a signature carries (PROTOCOL.agent,
// PROTOCOL.sshsig, RFC 4252).
const (
	// sessionBind is the extension an SSH client sends to bind its agent connection to a session.
	sessionBind = "session-bind@openssh.com"
	// userauthRequest is SSH_MSG_USERAUTH_REQUEST.
	userauthRequest = 50
	// sshsigMagic opens the data of an SSH signature.
	sshsigMagic = "SSHSIG"
	// maxSessionID bounds a session identifier, as OpenSSH's agent does.
	maxSessionID = 128
	// maxBinds bounds the bindings one connection records, as OpenSSH's agent does.
	maxBinds = 16
)

// The methods of a public key login (RFC 4252 and PROTOCOL).
const (
	methodPublicKey = "publickey"
	methodHostBound = "publickey-hostbound-v00@openssh.com"
)

// errMalformed reports data that fails to read as the message it starts like.
var errMalformed = errors.New("malformed")

// bind is one session binding an SSH client sent: the host key of the session, its identifier, and whether the
// connection carries the agent on to that host.
type bind struct {
	hostKey    ssh.PublicKey
	sessionID  []byte
	forwarding bool
}

// bindMsg is the body of a session-bind extension after its name.
type bindMsg struct {
	HostKey    []byte
	SessionID  []byte
	Signature  []byte
	Forwarding bool
}

// parseBind reads a session binding and checks the host key's signature over the session identifier.
func parseBind(contents []byte) (bind, error) {
	var m bindMsg
	// Turn away a body in another shape
	if err := ssh.Unmarshal(contents, &m); err != nil {
		return bind{}, err
	}
	// Turn away an identifier past the bound
	if len(m.SessionID) == 0 || len(m.SessionID) > maxSessionID {
		return bind{}, errMalformed
	}
	key, err := ssh.ParsePublicKey(m.HostKey)
	// Turn away a host key that fails to read
	if err != nil {
		return bind{}, err
	}
	var sig ssh.Signature
	// Turn away a signature that fails to read
	if err := ssh.Unmarshal(m.Signature, &sig); err != nil {
		return bind{}, err
	}
	// Turn away a binding the host key never signed
	if err := key.Verify(m.SessionID, &sig); err != nil {
		return bind{}, err
	}
	return bind{hostKey: key, sessionID: m.SessionID, forwarding: m.Forwarding}, nil
}

// login is what a public key login asks the key to sign: the session it belongs to, the user it logs in as, and the
// host key it names where the method binds one.
type login struct {
	sessionID []byte
	user      string
	hostKey   ssh.PublicKey
}

// userauthMsg is a public key login request with its signature to follow (RFC 4252 section 7).
type userauthMsg struct {
	SessionID  []byte
	Type       byte
	User       string
	Service    string
	Method     string
	SigFollows bool
	Algo       string
	Key        []byte
	Rest       []byte `ssh:"rest"`
}

// parseLogin reads data as a public key login for the key, the way OpenSSH's agent reads it.
func parseLogin(data []byte, key ssh.PublicKey) (login, error) {
	var m userauthMsg
	// Turn away data in another shape
	if err := ssh.Unmarshal(data, &m); err != nil {
		return login{}, err
	}
	signed, err := ssh.ParsePublicKey(m.Key)
	// Turn away a login for a key that fails to read
	if err != nil {
		return login{}, err
	}
	// Turn away a login of another kind, or for another key
	if len(m.SessionID) == 0 || m.Type != userauthRequest || !m.SigFollows || m.Service != "ssh-connection" ||
		!bytes.Equal(signed.Marshal(), key.Marshal()) {
		return login{}, errMalformed
	}
	l := login{sessionID: m.SessionID, user: m.User}
	// Read the host key a bound login names, and nothing past it
	switch m.Method {
	case methodHostBound:
		var hb struct {
			HostKey []byte
		}
		// Turn away a host key that fails to read, or data past it
		if err := ssh.Unmarshal(m.Rest, &hb); err != nil {
			return login{}, err
		}
		l.hostKey, err = ssh.ParsePublicKey(hb.HostKey)
		return l, err
	case methodPublicKey:
		// Turn away data past the key
		if len(m.Rest) != 0 {
			return login{}, errMalformed
		}
		return l, nil
	}
	return login{}, errMalformed
}

// sshsigMsg is the data of an SSH signature after its magic (PROTOCOL.sshsig section 3).
type sshsigMsg struct {
	Namespace string
	Reserved  []byte
	HashAlg   string
	Hash      []byte
}

// parseSSHSig reads data as an SSH signature and hands back its namespace.
func parseSSHSig(data []byte) (string, error) {
	rest, ok := bytes.CutPrefix(data, []byte(sshsigMagic))
	// Turn away data without the magic
	if !ok {
		return "", errMalformed
	}
	var m sshsigMsg
	// Turn away data in another shape, or with bytes past the hash
	if err := ssh.Unmarshal(rest, &m); err != nil {
		return "", err
	}
	// Turn away a signature without a namespace
	if m.Namespace == "" {
		return "", errMalformed
	}
	return m.Namespace, nil
}

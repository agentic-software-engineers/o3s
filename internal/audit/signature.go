package audit

import "github.com/agentic-software-engineers/o3s/internal/words"

// The rules that decide a signature the cage asks a key for.
const (
	// Window lets a signature through on a window open for its key and its destination or namespace.
	Window = "window"
	// Unbound turns away a signature by a key the home binds nowhere.
	Unbound = "unbound"
	// Elsewhere turns away a signature toward a destination or in a namespace outside the key's binding.
	Elsewhere = "elsewhere"
	// UnboundSession turns away a login on a connection whose SSH client bound no session, or one it carries on.
	UnboundSession = "unbound-session"
	// Unknown turns away data that is neither a login nor an SSH signature.
	Unknown = "unknown"
	// Closed turns away a signature whose window the user denied or left unanswered.
	Closed = "closed"
	// NoAgent turns away a signature by a key none of the user's agents holds or signs with.
	NoAgent = "no-agent"
)

// The protocols a signature authenticates with, as the events name them.
const (
	protocolLogin = "ssh-publickey"
	protocolSign  = "sshsig"
)

// serviceLogin is the service a login authenticates to.
const serviceLogin = "ssh"

// signName is the activity a signature in a namespace records, which OCSF leaves to the product.
const signName = "Sign"

// Signature is one signature the cage asked a key for, and how it went.
type Signature struct {
	// Key is the key by the name the home binds it under, or by its fingerprint where the home binds it nowhere.
	Key string
	// Fingerprint is the key's SHA256 fingerprint.
	Fingerprint string
	// User is the user a login logs in as, and empty for anything but a login.
	User string
	// Destination is the host a login goes to, empty where it is unknown or for a signature in a namespace.
	Destination string
	// Namespace is the namespace a signature signs in, empty for a login.
	Namespace string
	// Rule names the rule that decided the signature.
	Rule string
	// Allowed reports whether the signature went through.
	Allowed bool
}

// signature is the event of one signature the cage asked a key for: a logon for a login, and a sign for a signature in
// a namespace, let through or turned away by its rule.
func signature(s Signature) Event {
	e := Event{
		ActivityID:     activityLogon,
		CategoryUID:    categoryIAM,
		ClassUID:       classAuthenticate,
		User:           &User{Name: s.User},
		AuthProtocolID: authProtocolOther,
		AuthProtocol:   protocolLogin,
		Unmapped: &Unmapped{Signature: &SignatureFields{
			Key: s.Key, Fingerprint: s.Fingerprint, Destination: s.Destination, Namespace: s.Namespace, Rule: s.Rule,
		}},
	}
	e.Service = &Service{Name: serviceLogin}
	// Name the destination a login goes to, where it is known
	if s.Destination != "" {
		e.DstEndpoint = &Endpoint{Hostname: s.Destination}
	}
	// Record anything but a login as a sign by the cage, for the namespace it names
	if s.User == "" {
		e.ActivityID, e.ActivityName, e.AuthProtocol = activityOther, signName, protocolSign
		e.User = &User{Name: grantee}
		e.Service = &Service{Name: words.Or(s.Namespace, protocolSign)}
	}
	e.TypeUID = e.ClassUID*100 + e.ActivityID
	e.Metadata.Profiles = []string{profileSecurityControl}
	e.ActionID, e.DispositionID, e.SeverityID, e.StatusID = actionAllowed, dispositionAllowed, severityInformation, statusSuccess
	// Mark a turned away signature as blocked and of low severity
	if !s.Allowed {
		e.ActionID, e.DispositionID, e.SeverityID, e.StatusID = actionDenied, dispositionBlocked, severityLow, statusFailure
	}
	return e
}

// signed spells a signature event's short line: what it signed for, with the key and the rule.
func signed(e Event) string {
	s := e.Unmapped.Signature
	// Spell anything but a login as a sign, in its namespace where it names one
	if e.ActivityID == activityOther {
		in := ""
		// Name the namespace the signature is in
		if s.Namespace != "" {
			in = " in " + s.Namespace
		}
		return "SSH:SIGN " + verdict(e) + " " + s.Key + in + " [rule:" + s.Rule + "]"
	}
	to := s.Destination
	// Name a destination that stayed unknown
	if to == "" {
		to = "unknown host"
	}
	return "SSH:LOGIN " + verdict(e) + " " + s.Key + " to " + e.User.Name + "@" + to + " [rule:" + s.Rule + "]"
}

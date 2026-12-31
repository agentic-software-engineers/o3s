package config

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ErrUnknownKey marks a key the home binds nowhere.
var ErrUnknownKey = errors.New("unknown key")

// KeyKind is the kind of a key the home holds.
type KeyKind string

// The kinds of key a home holds.
const (
	// KeySSH is a key in the user's SSH agent that the cage signs with.
	KeySSH KeyKind = "ssh"
	// KeyAge is an age key on this machine that decrypts the home's secrets.
	KeyAge KeyKind = "age"
)

// Key is a key the home holds. An SSH key is bound by its fingerprint to the destinations it logs in to and the
// signature namespaces it signs in.
type Key struct {
	// Name is the key's label, the comment or fingerprint it was bound by.
	Name string `json:"name"`
	// Kind is the key's kind, ssh or age.
	Kind KeyKind `json:"kind"`
	// Fingerprint is an SSH key's SHA256 fingerprint, the one name the cage's agent takes the key by.
	Fingerprint string `json:"fingerprint,omitempty"`
	// Destinations are the hosts the key logs in to, each by the name the host's known_hosts files list it under.
	Destinations []string `json:"destinations,omitempty"`
	// Namespaces are the signature namespaces the key signs in, such as git for commits.
	Namespaces []string `json:"namespaces,omitempty"`
}

// KeyBinding names a key, its kind, an SSH key's fingerprint and what to bind it to.
type KeyBinding struct {
	Name         string
	Kind         KeyKind
	Fingerprint  string
	Destinations []string
	Namespaces   []string
}

// fingerprintForm matches an SSH key's SHA256 fingerprint as ssh-add lists it: the 32-byte digest in base64 without
// padding, whose last character carries two clear low bits.
var fingerprintForm = regexp.MustCompile(`^SHA256:[A-Za-z0-9+/]{42}[AEIMQUYcgkosw048]$`)

// Address is the form a destination is looked up by, its host with SSH's own port where it names none, and without
// the user it names.
func Address(destination string) string {
	_, destination = SplitDestination(destination)
	// Keep a destination that names its port
	if _, _, err := net.SplitHostPort(destination); err == nil {
		return destination
	}
	return net.JoinHostPort(destination, "22")
}

// Destination finds the destination of the key a login as the user goes to, among the ones whose host the check
// takes: one that names the user first, and a bare host, which allows any user, after it.
func (k Key) Destination(user string, host func(destination string) bool) (string, bool) {
	bare := ""
	// Look at each destination of the key
	for _, d := range k.Destinations {
		named, _ := SplitDestination(d)
		// Pass over a destination of another user or another host
		if named != "" && named != user || !host(d) {
			continue
		}
		// Take a destination that names the user at once
		if named != "" {
			return d, true
		}
		// Keep the first bare host for a login no named user claims
		if bare == "" {
			bare = d
		}
	}
	return bare, bare != ""
}

// Reaches reports whether an SSH key logs in as the user to the host on the port, by the names its destinations give.
func (k Key) Reaches(user, host string, port int) bool {
	want := net.JoinHostPort(host, strconv.Itoa(port))
	_, ok := k.Destination(user, func(d string) bool { return Address(d) == want })
	return k.Kind == KeySSH && ok
}

// SplitDestination parts a destination into the user it names, empty where it allows any user, and its host.
func SplitDestination(d string) (user, host string) {
	// Read a user apart where the destination names one
	if u, h, ok := strings.Cut(d, "@"); ok {
		return u, h
	}
	return "", d
}

// CheckDestination holds a destination to the forms known_hosts lists a host under: a domain or an address, with a
// port where the host listens on another than SSH's own, and the user it logs in as where it names one.
func CheckDestination(d string) error {
	user, host := SplitDestination(d)
	// Turn away an empty user, or one with spaces or a second @
	if strings.Contains(d, "@") && (user == "" || strings.ContainsAny(user, " \t\r\n@")) {
		return fmt.Errorf("%w destination %q: name the user as in git@host, or the host alone for any user", ErrInvalid, d)
	}
	d = host
	// Read a host with its port apart, where the destination names one
	if h, port, err := net.SplitHostPort(d); err == nil {
		n, perr := strconv.Atoi(port)
		// Turn away a port outside the range a host listens on
		if perr != nil || n < 1 || n > 65535 {
			return fmt.Errorf("%w destination %q: name a host, or a host and its port as in host:2222", ErrInvalid, d)
		}
		host = h
	}
	// Take an address as it stands
	if _, err := netip.ParseAddr(host); err == nil {
		return nil
	}
	// Turn away anything but a single domain
	if strings.HasPrefix(host, "*.") || !domainName.MatchString(host) {
		return fmt.Errorf("%w destination %q: name a single host, as known_hosts lists it", ErrInvalid, d)
	}
	return nil
}

// CheckNamespace holds a signature namespace to the form SSH signatures take: a word without spaces.
func CheckNamespace(ns string) error {
	// Turn away an empty namespace or one with spaces
	if ns == "" || strings.ContainsAny(ns, " \t\r\n") {
		return fmt.Errorf("%w namespace %q: name a namespace without spaces, as in git", ErrInvalid, ns)
	}
	return nil
}

// checkKey holds a key's name, kind, destinations and namespaces to their forms.
func checkKey(k Key) error {
	// Turn away a key without a name
	if strings.TrimSpace(k.Name) == "" {
		return fmt.Errorf("%w key: name it by its comment or its SHA256 fingerprint", ErrInvalid)
	}
	// Hold each kind to what it binds
	switch k.Kind {
	case KeyAge:
		// Turn away an age key bound to a host, a namespace or a fingerprint
		if len(k.Destinations) > 0 || len(k.Namespaces) > 0 || k.Fingerprint != "" {
			return fmt.Errorf("%w key %s: it is an age key, and hosts, namespaces and fingerprints bind SSH keys alone", ErrInvalid, k.Name)
		}
		return nil
	case KeySSH:
		// Turn away an SSH key without its fingerprint in full
		if !fingerprintForm.MatchString(k.Fingerprint) {
			return fmt.Errorf("%w key %s: bind it by its SHA256 fingerprint, as o3s key add finds it", ErrInvalid, k.Name)
		}
		// Turn away an SSH key bound to nothing
		if len(k.Destinations) == 0 && len(k.Namespaces) == 0 {
			return fmt.Errorf("%w key %s: bind it to a host with --host or a namespace with --sign", ErrInvalid, k.Name)
		}
	default:
		return fmt.Errorf("%w key %s: name its kind, ssh or age", ErrInvalid, k.Name)
	}
	// Check every destination
	for _, d := range k.Destinations {
		// Name the first destination in another form
		if err := CheckDestination(d); err != nil {
			return err
		}
	}
	// Check every namespace
	for _, ns := range k.Namespaces {
		// Name the first namespace in another form
		if err := CheckNamespace(ns); err != nil {
			return err
		}
	}
	return nil
}

// BindKey binds a key to more destinations and namespaces, adding the key where the home lacks it, and reports
// whether the key is new. A known key keeps its kind and its fingerprint, and each fingerprint binds under one name.
func (c *Config) BindKey(b KeyBinding) (bool, error) {
	k, added := Key{Name: b.Name, Kind: b.Kind, Fingerprint: b.Fingerprint}, true
	i := slices.IndexFunc(c.Keys, func(k Key) bool { return k.Name == b.Name })
	// Start from the key the home binds already
	if i >= 0 {
		k, added = c.Keys[i], false
	}
	// Turn away a binding of another kind than the key's
	if k.Kind != b.Kind {
		return false, fmt.Errorf("%w key %s: it is an %s key, and the binding is for an %s key", ErrInvalid, k.Name, k.Kind, b.Kind)
	}
	// Turn away another key under a bound name
	if b.Fingerprint != "" && b.Fingerprint != k.Fingerprint {
		return false, fmt.Errorf("%w key %s: it binds %s, so name the other key apart", ErrInvalid, k.Name, k.Fingerprint)
	}
	// Turn away a key bound already under another name
	if j := slices.IndexFunc(c.Keys, func(o Key) bool { return o.Fingerprint != "" && o.Fingerprint == k.Fingerprint }); added && j >= 0 {
		return false, fmt.Errorf("%w key %s: %s binds it already, so widen that one", ErrInvalid, k.Name, c.Keys[j].Name)
	}
	k.Destinations = merged(k.Destinations, b.Destinations)
	k.Namespaces = merged(k.Namespaces, b.Namespaces)
	// Turn away a binding that breaks a rule, leaving the keys as they were
	if err := checkKey(k); err != nil {
		return false, err
	}
	// Add a new key, or take the wider binding of a known one
	if added {
		c.Keys = append(c.Keys, k)
	} else {
		c.Keys[i] = k
	}
	return added, nil
}

// merged is the sorted union of two lists, each entry once.
func merged(a, b []string) []string {
	out := slices.Concat(a, b)
	slices.Sort(out)
	return slices.Compact(out)
}

// UnbindKey takes a key off the home.
func (c *Config) UnbindKey(name string) error {
	i := slices.IndexFunc(c.Keys, func(k Key) bool { return k.Name == name })
	// Turn away a key the home binds nowhere
	if i < 0 {
		return fmt.Errorf("%w %s", ErrUnknownKey, name)
	}
	c.Keys = slices.Delete(c.Keys, i, i+1)
	return nil
}

// FindKey hands back the key the home binds under the name.
func (c *Config) FindKey(name string) (Key, bool) {
	i := slices.IndexFunc(c.Keys, func(k Key) bool { return k.Name == name })
	// Report a key the home binds nowhere
	if i < 0 {
		return Key{}, false
	}
	return c.Keys[i], true
}

// KeysOfKind lists the keys of one kind, in their order.
func KeysOfKind(keys []Key, kind KeyKind) []Key {
	var out []Key
	// Keep every key of the kind
	for _, k := range keys {
		// Take a key of the kind asked for
		if k.Kind == kind {
			out = append(out, k)
		}
	}
	return out
}

// IsKeyName reports whether a name reads as the name of an age key on the host, the way a job's policy names it.
func IsKeyName(name string) bool {
	return jobName.MatchString(name)
}

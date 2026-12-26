// Package standin defines what the cage holds in place of a secret or of a token a host hands back: a core of hex the
// proxy draws or derives, alone or in the shape of the token it stands in for, which the cage's credential helpers
// recognize.
package standin

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strconv"
)

// prefix starts every stand-in, a secret's marker among them.
const prefix = "o3s-"

// size is how many random bytes a stand-in carries, as lower-case hex after its prefix.
const size = 32

// core is the part every stand-in carries: its prefix and its random bytes as lower-case hex.
var core = prefix + "[0-9a-f]{" + strconv.Itoa(hex.EncodedLen(size)) + "}"

// shape matches a stand-in whole: a core alone, a core after the segments that name a token's kind with lower-case hex
// grown on, or a core as the signature of a JWT whose header and claims it keeps.
var shape = regexp.MustCompile("^(?:" + core + "|" + kindSegments + core + "(?:-[0-9a-f]+)?|" + jwtParts + core + ")$")

// markerShape matches a secret's marker whole: a bare core.
var markerShape = regexp.MustCompile("^" + core + "$")

// keyShape matches a home's key whole: its random bytes as lower-case hex.
var keyShape = regexp.MustCompile("^[0-9a-f]{" + strconv.Itoa(hex.EncodedLen(size)) + "}$")

// New draws a fresh stand-in.
func New() (string, error) {
	b := make([]byte, size)
	// Hand back randomness that fails to draw
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(b), nil
}

// NewKey draws a fresh key for a home, from which the marker of each of its secrets derives.
func NewKey() (string, error) {
	b := make([]byte, size)
	// Hand back randomness that fails to draw
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// IsKey reports whether a value takes the exact shape of a home's key, as NewKey draws it.
func IsKey(value string) bool {
	return keyShape.MatchString(value)
}

// Marker derives the marker the cage holds in place of one secret of a home: the HMAC-SHA256 of the secret's name under
// the home's key, in a stand-in's shape. Each secret gets a marker of its own, the same one every time, and the marker
// of one secret tells nothing of another's.
func Marker(key, secret string) string {
	mac := hmac.New(sha256.New, []byte(key))
	_, _ = mac.Write([]byte(secret))
	return prefix + hex.EncodeToString(mac.Sum(nil))
}

// Is reports whether a value takes one of a stand-in's exact shapes.
func Is(value string) bool {
	return shape.MatchString(value)
}

// IsMarker reports whether a value takes a secret's marker's exact shape, a bare core.
func IsMarker(value string) bool {
	return markerShape.MatchString(value)
}

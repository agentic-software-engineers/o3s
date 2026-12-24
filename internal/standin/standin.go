// Package standin defines what the cage holds in place of a token a host hands back: a core of random hex the proxy
// draws, alone or in the shape of the token it stands in for, which the cage's credential helpers recognize.
package standin

import (
	"crypto/rand"
	"encoding/hex"
	"regexp"
	"strconv"
)

// prefix starts every stand-in, as it starts the home's marker.
const prefix = "o3s-"

// size is how many random bytes a stand-in carries, as lower-case hex after its prefix.
const size = 32

// core is the part every stand-in carries: its prefix and its random bytes as lower-case hex.
var core = prefix + "[0-9a-f]{" + strconv.Itoa(hex.EncodedLen(size)) + "}"

// shape matches a stand-in whole: a core alone, a core after the segments that name a token's kind with lower-case hex
// grown on, or a core as the signature of a JWT whose header and claims it keeps.
var shape = regexp.MustCompile("^(?:" + core + "|" + kindSegments + core + "(?:-[0-9a-f]+)?|" + jwtParts + core + ")$")

// New draws a fresh stand-in.
func New() (string, error) {
	b := make([]byte, size)
	// Hand back randomness that fails to draw
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(b), nil
}

// Is reports whether a value takes one of a stand-in's exact shapes.
func Is(value string) bool {
	return shape.MatchString(value)
}

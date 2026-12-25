// Package standin defines what the cage holds in place of a token a host hands back for a secret: one shape, which the
// proxy draws and the cage's credential helpers recognize.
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

// shape matches a stand-in whole: its prefix and its random bytes as lower-case hex.
var shape = regexp.MustCompile("^" + prefix + "[0-9a-f]{" + strconv.Itoa(hex.EncodedLen(size)) + "}$")

// New draws a fresh stand-in.
func New() (string, error) {
	b := make([]byte, size)
	// Hand back randomness that fails to draw
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(b), nil
}

// Is reports whether a value takes a stand-in's exact shape.
func Is(value string) bool {
	return shape.MatchString(value)
}

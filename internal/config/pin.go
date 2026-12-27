package config

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
)

// pinPrefix names the hash a pin carries, as a pin-sha256 of RFC 7469 does.
const pinPrefix = "sha256/"

// errPin reports a pin in another form than sha256/ and the base64 SHA-256 of a key.
var errPin = errors.New("a pin reads sha256/ and the base64 SHA-256 of a key")

// ParsePin reads the SHA-256 a pin names, the hash of a key's SubjectPublicKeyInfo.
func ParsePin(pin string) ([sha256.Size]byte, error) {
	var sum [sha256.Size]byte
	text, ok := strings.CutPrefix(pin, pinPrefix)
	// Turn away a pin that names another hash or none
	if !ok {
		return sum, errPin
	}
	b, err := base64.StdEncoding.Strict().DecodeString(text)
	// Turn away a hash in another encoding or of another length
	if err != nil || len(b) != sha256.Size {
		return sum, errPin
	}
	copy(sum[:], b)
	return sum, nil
}

package release

import (
	_ "embed"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// cageFile is the pin of the cage image this binary carries.
//
//go:embed cage.env
var cageFile []byte

// ErrPin marks a pin file whose cage image is malformed.
var ErrPin = errors.New("malformed cage pin")

// Pin is a version of the cage image and the digest it was built at.
type Pin struct {
	Version, Digest string
}

// Set reports whether the pin names a cage image.
func (p Pin) Set() bool { return p.Version != "" }

// cageVersion matches the cage image's own versions: its build day, and a count for a further build that day.
var cageVersion = regexp.MustCompile(`^[0-9]{4}\.[0-9]{2}\.[0-9]{2}(\.[1-9][0-9]*)?$`)

// imageDigest matches a well-formed image digest.
var imageDigest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// Cage hands back the pin of the cage image this binary carries.
func Cage() (Pin, error) {
	return ParseCage(cageFile)
}

// ParseCage reads a pin file: the version and digest of the cage image, both well formed or both empty.
func ParseCage(data []byte) (Pin, error) {
	var p Pin
	// Read every line that carries a value
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSpace(line)
		// Pass over comments and blank lines
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		// Turn away a line that lacks a value
		if !ok {
			return Pin{}, fmt.Errorf("%w: %q", ErrPin, line)
		}
		switch key {
		case "CAGE_VERSION":
			p.Version = value
		case "CAGE_DIGEST":
			p.Digest = value
		default:
			return Pin{}, fmt.Errorf("%w: unknown key %q", ErrPin, key)
		}
	}
	// Take a pin that awaits its first build
	if p == (Pin{}) {
		return p, nil
	}
	// Turn away a pin whose parts are off their form
	if !cageVersion.MatchString(p.Version) || !imageDigest.MatchString(p.Digest) {
		return Pin{}, fmt.Errorf("%w: version %q, digest %q", ErrPin, p.Version, p.Digest)
	}
	return p, nil
}

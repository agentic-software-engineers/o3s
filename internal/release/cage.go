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

// Ref is the reference that names the cage image at the pin's version and digest.
func (p Pin) Ref() string { return CageImage + ":" + p.Version + "@" + p.Digest }

// cageRef matches a reference to the cage image at one of its own versions, the moment of its commit, and a digest.
var cageRef = regexp.MustCompile(`^` + regexp.QuoteMeta(CageImage) + `:([0-9]{4}\.[0-9]{2}\.[0-9]{2}\.[0-9]{6})@(sha256:[0-9a-f]{64})$`)

// Cage hands back the pin of the cage image this binary carries.
func Cage() (Pin, error) {
	return ParseCage(cageFile)
}

// ParseCage reads a pin file: one reference to the cage image at its version and digest, or an empty value.
func ParseCage(data []byte) (Pin, error) {
	var ref string
	// Read every line that carries a value
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSpace(line)
		// Pass over comments and blank lines
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		// Turn away a line that names another key or lacks a value
		if !ok || key != "CAGE_IMAGE" {
			return Pin{}, fmt.Errorf("%w: %q", ErrPin, line)
		}
		ref = value
	}
	// Take a pin that awaits its first build
	if ref == "" {
		return Pin{}, nil
	}
	m := cageRef.FindStringSubmatch(ref)
	// Turn away a reference off its form
	if m == nil {
		return Pin{}, fmt.Errorf("%w: %q", ErrPin, ref)
	}
	return Pin{Version: m[1], Digest: m[2]}, nil
}

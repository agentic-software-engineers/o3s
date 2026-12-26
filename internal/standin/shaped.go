package standin

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// The patterns of the parts a shaped stand-in keeps from its token.
const (
	// kindSegments matches the segments in front of a token that name its kind, each lower-case letters followed by
	// digits, closed by a dash, an underscore or a dot.
	kindSegments = "(?:" + kindSegment + ")*"
	// kindSegment matches one segment that names a token's kind.
	kindSegment = "[a-z]+[0-9]*[-_.]"
	// jwtParts matches a JWT's header and claims, each base64url, closed by the dot in front of the signature.
	jwtParts = "[A-Za-z0-9_-]+\\.[A-Za-z0-9_-]+\\."
)

// The bounds of the kind a stand-in keeps from its token, so a token's random body stays with the token.
const (
	// maxKind is the longest run of segments in front of a token a stand-in keeps as its kind.
	maxKind = 16
	// maxSegment is the longest segment a kind takes, its closing mark aside, as a kind's names are short words.
	maxSegment = 8
)

var (
	// cores matches every core in a text.
	cores = regexp.MustCompile(core)
	// segmentOf matches the segment at the front of a text that names a token's kind.
	segmentOf = regexp.MustCompile("^" + kindSegment)
)

// Shaped draws a stand-in in the shape of a token, for a tool that reads its tokens. A JWT keeps its header and claims,
// which the tool reads, with a core as its signature. Any other token keeps the segments in front that name its kind,
// and the stand-in grows lower-case hex until it is as long as the token, for a tool that checks the length.
func Shaped(token string) (string, error) {
	return ShapedUntil(token, time.Time{})
}

// ShapedUntil draws a stand-in in the shape of a token as Shaped does, and gives a JWT's stand-in the end as its exp
// claim where the end is set, so a tool sees a token that lasts while the host keeps the real one fresh.
func ShapedUntil(token string, end time.Time) (string, error) {
	c, err := New()
	// Hand back randomness that fails to draw
	if err != nil {
		return "", err
	}
	// Keep the header and the claims of a JWT, with the end as its exp where one is given
	if header, claims, ok := jwt(token); ok {
		// Keep the claims as they are where no end is given
		if end.IsZero() {
			return header + "." + claims + "." + c, nil
		}
		claims, err = withExp(claims, end)
		// Hand back claims that fail to read
		if err != nil {
			return "", err
		}
		return header + "." + claims + "." + c, nil
	}
	kind := kindOf(token)
	// Keep no kind that runs past its bound or leaves the token without a body
	if len(kind) > maxKind || len(kind) == len(token) {
		kind = ""
	}
	s := kind + c
	short := len(token) - len(s) - 1
	// Grow the stand-in to the token's length where the token runs longer
	if short > 0 {
		b := make([]byte, (short+1)/2)
		// Hand back randomness that fails to draw
		if _, err := rand.Read(b); err != nil {
			return "", err
		}
		s += "-" + hex.EncodeToString(b)[:short]
	}
	return s, nil
}

// kindOf hands back the segments in front of a token that name its kind, each a short word with its digits, up to the
// first segment that reads otherwise.
func kindOf(token string) string {
	kind := ""
	// Take each segment in turn while it reads as part of a kind
	for {
		segment := segmentOf.FindString(token[len(kind):])
		// Stop at a segment that reads as no part of a kind or runs past a kind's short name
		if segment == "" || len(segment)-1 > maxSegment {
			return kind
		}
		kind += segment
	}
}

// withExp hands back base64url claims with the end as their exp, every other claim kept with its numbers as written.
func withExp(claims string, end time.Time) (string, error) {
	data, _ := base64.RawURLEncoding.DecodeString(claims)
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var m map[string]any
	// Hand back claims that fail to read as an object
	if err := dec.Decode(&m); err != nil || m == nil {
		return "", fmt.Errorf("JWT claims that read as no object: %w", err)
	}
	m["exp"] = end.Unix()
	out, err := json.Marshal(m)
	// Hand back claims that fail to write
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(out), nil
}

// jwt hands back the header and the claims of a JWT, and reports whether the token is one: three base64url parts whose
// header reads as a JSON object that names its algorithm.
func jwt(token string) (string, string, bool) {
	parts := strings.Split(token, ".")
	// Read as a JWT three parts alone, each holding text
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return "", "", false
	}
	header, err := base64.RawURLEncoding.DecodeString(parts[0])
	// Read as a JWT a header in base64url alone
	if err != nil {
		return "", "", false
	}
	var h struct {
		Alg string `json:"alg"`
	}
	// Read as a JWT a header that names its algorithm alone
	if json.Unmarshal(header, &h) != nil || h.Alg == "" {
		return "", "", false
	}
	// Read as a JWT claims in base64url alone
	if _, err := base64.RawURLEncoding.DecodeString(parts[1]); err != nil {
		return "", "", false
	}
	return parts[0], parts[1], true
}

// Find hands back the core of every stand-in a text holds, in the order the text holds them.
func Find(text string) []string {
	return cores.FindAllString(text, -1)
}

// Core hands back the core a stand-in carries, which names it whatever its shape, and empty for a value without one.
func Core(standIn string) string {
	return cores.FindString(standIn)
}

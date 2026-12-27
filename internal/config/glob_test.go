package config_test

import (
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// A path glob matches * with at least one character within one segment and ** across any number of segments, and
// nothing beyond.
func TestMatchPathReadsSegments(t *testing.T) {
	tests := []struct {
		glob, path string
		want       bool
	}{
		{fixture.PathGlob, fixture.InsidePath, true},
		{fixture.PathGlob, "/v4", true},
		{fixture.PathGlob, fixture.OutsidePath, false},
		{fixture.SegmentGlob, fixture.InsidePath, true},
		{fixture.SegmentGlob, "/v4/zones/one/records", false},
		{fixture.SegmentGlob, "/v4/records", false},
		{"/v4/zone-*", "/v4/zone-one", true},
		{"/v4/zone-*", "/v4/zone-one/records", false},
		{"/**/records", fixture.InsidePath, true},
		{fixture.SegmentGlob, fixture.EmptySegmentPath, false},
		{"/v4/zone-*", "/v4/zone-", false},
		{fixture.InsidePath, fixture.InsidePath, true},
		{fixture.InsidePath, fixture.InsidePath + "/", false},
		{"/v4/[a]", "/v4/[a]", true},
	}
	// Match every path against its glob
	for _, tt := range tests {
		// Report a match that differs
		if got := config.MatchPath(tt.glob, tt.path); got != tt.want {
			t.Errorf("MatchPath(%q, %q) = %v, want %v", tt.glob, tt.path, got, tt.want)
		}
	}
}

// A request reaches an endpoint where both paths read alike once cleaned, with the trailing slash trimmed, in any
// case.
func TestMatchEndpointReadsTheCleanPath(t *testing.T) {
	tests := []struct {
		endpoint, path string
		want           bool
	}{
		{fixture.TokenPath, fixture.TokenPath, true},
		{fixture.TokenPath, fixture.TokenPath + "/", true},
		{fixture.TokenPath + "/", fixture.TokenPath, true},
		{fixture.TokenPath, "/" + fixture.TokenPath, true},
		{fixture.TokenPath, "/./" + fixture.TokenPath, true},
		{fixture.TokenPath, fixture.OutsidePath + "/../.." + fixture.TokenPath, true},
		{fixture.TokenPath, strings.ToUpper(fixture.TokenPath), true},
		{fixture.TokenPath, fixture.TokenPath + "s", false},
		{fixture.TokenPath, fixture.TokenPath + fixture.InsidePath, false},
		{fixture.TokenPath, "/", false},
		{fixture.TokenPath, "", false},
	}
	// Match every path against its endpoint
	for _, tt := range tests {
		// Report a match that differs
		if got := config.MatchEndpoint(tt.endpoint, tt.path); got != tt.want {
			t.Errorf("MatchEndpoint(%q, %q) = %v, want %v", tt.endpoint, tt.path, got, tt.want)
		}
	}
}

// A path glob agrees with a matcher that tries every split, on globs and paths drawn at random.
func TestMatchPathAgreesWithTheMatcherThatTriesEverySplit(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // a seeded draw repeats the same cases on every run
	globParts := []string{"a", "b", "ab", "*", "a*", "*b", "a*b", "*a*", "**"}
	pathParts := []string{"", "a", "b", "ab", "ba", "aab", "abb", "bab"}
	// Compare both matchers on every drawn case
	for range 100000 {
		glob := drawn(r, globParts)
		path := drawn(r, pathParts)
		// Report a case the matchers read apart
		if got, want := config.MatchPath(glob, path), everySplit(glob, path); got != want {
			t.Fatalf("MatchPath(%q, %q) = %v, want %v", glob, path, got, want)
		}
	}
}

// A glob with many stars finishes at once on a long segment the cage picks.
func TestMatchPathFinishesOnALongSegment(t *testing.T) {
	start := time.Now()

	config.MatchPath("/*a*a*b", "/"+strings.Repeat("a", 2000))

	// Require an answer well under a second
	if took := time.Since(start); took > 100*time.Millisecond {
		t.Errorf("MatchPath on a long segment took %v, want well under a second", took)
	}
}

// A glob with many ** finishes at once on a deep path the cage picks.
func TestMatchPathFinishesOnADeepPath(t *testing.T) {
	start := time.Now()

	config.MatchPath("/**/a/**/a/**/b", strings.Repeat("/a", 1000))

	// Require an answer well under a second
	if took := time.Since(start); took > 100*time.Millisecond {
		t.Errorf("MatchPath on a deep path took %v, want well under a second", took)
	}
}

// drawn joins one to four parts drawn at random into a path that starts at the root.
func drawn(r *rand.Rand, parts []string) string {
	segs := make([]string, 1+r.IntN(4))
	// Draw every segment
	for i := range segs {
		segs[i] = parts[r.IntN(len(parts))]
	}
	return "/" + strings.Join(segs, "/")
}

// everySplit matches a path against a glob by trying every split, * taking at least one character within a segment
// and ** any number of whole segments.
func everySplit(glob, path string) bool {
	return segmentsSplit(strings.Split(glob, "/"), strings.Split(path, "/"))
}

// segmentsSplit matches the segments of a path against a glob's by trying every number of segments for each **.
func segmentsSplit(glob, path []string) bool {
	// Match an empty glob with an empty path alone
	if len(glob) == 0 {
		return len(path) == 0
	}
	// Let ** take every number of segments
	if glob[0] == "**" {
		// Try the rest of the glob after each number of segments
		for i := range len(path) + 1 {
			// Report the first split that matches
			if segmentsSplit(glob[1:], path[i:]) {
				return true
			}
		}
		return false
	}
	return len(path) > 0 && segmentSplit(glob[0], path[0]) && segmentsSplit(glob[1:], path[1:])
}

// segmentSplit matches a segment against a glob's by trying every run of one character or more for each *.
func segmentSplit(glob, seg string) bool {
	star := strings.IndexByte(glob, '*')
	// Match a segment without a star as it stands
	if star < 0 {
		return glob == seg
	}
	// Require the text before the star at the start
	if !strings.HasPrefix(seg, glob[:star]) {
		return false
	}
	rest := seg[star:]
	// Let the star take each run of one character or more
	for i := 1; i <= len(rest); i++ {
		// Report the first run after which the rest matches
		if segmentSplit(glob[star+1:], rest[i:]) {
			return true
		}
	}
	return false
}

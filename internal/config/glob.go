package config

import (
	"path"
	"strings"
)

// globStar is the segment of a path glob that stands for any number of segments.
const globStar = "**"

// MatchPath reports whether a path matches a glob, * matching at least one character within one segment and ** across
// any number of whole segments. The path comes without its query. It takes time linear in the glob and the path, as
// the cage picks the path.
func MatchPath(glob, path string) bool {
	return matchSegments(strings.Split(glob, "/"), strings.Split(path, "/"))
}

// MatchEndpoint reports whether a request's path reaches an endpoint's path, both read once cleaned, with the trailing
// slash trimmed and in any case, so every spelling a host may read as the endpoint matches it.
func MatchEndpoint(endpoint, requested string) bool {
	return endpoint != "" && requested != "" && strings.EqualFold(cleanEndpoint(endpoint), cleanEndpoint(requested))
}

// cleanEndpoint reads a path from the root once cleaned, without its trailing slash.
func cleanEndpoint(p string) string {
	return strings.TrimSuffix(path.Clean("/"+p), "/")
}

// matchSegments reports whether the segments of a path match those of a glob. The glob splits at each ** into runs of
// plain segments: the first run holds the start of the path, the last run its end, and each run between takes the
// leftmost place left for it, which leaves the most room to the runs after it.
func matchSegments(glob, path []string) bool {
	runs := [][]string{nil}
	// Split the glob into its runs of plain segments
	for _, seg := range glob {
		// Start a new run after each **
		if seg == globStar {
			runs = append(runs, nil)
			continue
		}
		runs[len(runs)-1] = append(runs[len(runs)-1], seg)
	}
	// Match a glob without ** segment by segment
	if len(runs) == 1 {
		return len(path) == len(runs[0]) && runAt(runs[0], path)
	}
	first, last := runs[0], runs[len(runs)-1]
	// Require the first run at the start and the last run at the end, apart from each other
	if len(first)+len(last) > len(path) || !runAt(first, path) || !runAt(last, path[len(path)-len(last):]) {
		return false
	}
	rest := path[len(first) : len(path)-len(last)]
	// Place each run between at its leftmost match
	for _, run := range runs[1 : len(runs)-1] {
		i := runIndex(run, rest)
		// Turn away a path that leaves no room for the run
		if i < 0 {
			return false
		}
		rest = rest[i+len(run):]
	}
	return true
}

// runAt reports whether a run of plain glob segments matches the path's segments at its start.
func runAt(run, path []string) bool {
	// Match each segment of the run in turn
	for i, seg := range run {
		// Turn away a segment that misses the glob's
		if !matchSegment(seg, path[i]) {
			return false
		}
	}
	return true
}

// runIndex is the first place in the path where a run of plain glob segments matches, and -1 where none does.
func runIndex(run, path []string) int {
	// Try every place the run fits in
	for i := 0; i+len(run) <= len(path); i++ {
		// Take the first place the run matches
		if runAt(run, path[i:]) {
			return i
		}
	}
	return -1
}

// matchSegment reports whether one segment of a path matches a glob's, each * taking a run of at least one character.
// Each part between two stars takes its leftmost place after at least one character, which leaves the most room to
// the parts after it.
func matchSegment(glob, seg string) bool {
	parts := strings.Split(glob, "*")
	// Match a segment without a star as it stands
	if len(parts) == 1 {
		return glob == seg
	}
	// Require the text before the first star at the start
	if !strings.HasPrefix(seg, parts[0]) {
		return false
	}
	seg = seg[len(parts[0]):]
	// Find each middle part at its leftmost place, after at least one character for the star before it
	for _, part := range parts[1 : len(parts)-1] {
		// Turn away a segment without a character left for the star
		if seg == "" {
			return false
		}
		i := strings.Index(seg[1:], part)
		// Turn away a segment that lacks the part
		if i < 0 {
			return false
		}
		seg = seg[1+i+len(part):]
	}
	last := parts[len(parts)-1]
	return len(seg) > len(last) && strings.HasSuffix(seg, last)
}

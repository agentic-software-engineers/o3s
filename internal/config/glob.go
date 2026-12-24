package config

import "strings"

// globStar is the segment of a path glob that stands for any number of segments.
const globStar = "**"

// MatchPath reports whether a path matches a glob, * matching at least one character within one segment and ** across
// any number of whole segments. The path comes without its query.
func MatchPath(glob, path string) bool {
	return matchSegments(strings.Split(glob, "/"), strings.Split(path, "/"))
}

// matchSegments reports whether the segments of a path match those of a glob, one by one.
func matchSegments(glob, path []string) bool {
	// Match the glob's segments in turn
	for len(glob) > 0 {
		// Let ** take every number of the path's segments, none included
		if glob[0] == globStar {
			// Try the rest of the glob after each number of segments
			for i := range len(path) + 1 {
				// Report the first split that matches
				if matchSegments(glob[1:], path[i:]) {
					return true
				}
			}
			return false
		}
		// Turn away a path that ends early or whose segment misses the glob's
		if len(path) == 0 || !matchSegment(glob[0], path[0]) {
			return false
		}
		glob, path = glob[1:], path[1:]
	}
	return len(path) == 0
}

// matchSegment reports whether one segment of a path matches a glob's, each * taking a run of at least one character.
func matchSegment(glob, seg string) bool {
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
	// Let the star take each run of one character or more, and match the rest of the glob after it
	for i := 1; i <= len(rest); i++ {
		// Report the first run after which the rest matches
		if matchSegment(glob[star+1:], rest[i:]) {
			return true
		}
	}
	return false
}

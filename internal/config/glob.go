package config

import "strings"

// globStar is the segment of a path glob that stands for any number of segments.
const globStar = "**"

// MatchPath reports whether a path matches a glob, * matching within one segment and ** across any number of whole
// segments. The path comes without its query.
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

// matchSegment reports whether one segment of a path matches a glob's, each * taking any run of characters.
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
	last := parts[len(parts)-1]
	// Find each middle part in order, each after the one before
	for _, part := range parts[1 : len(parts)-1] {
		i := strings.Index(seg, part)
		// Turn away a segment that lacks the part
		if i < 0 {
			return false
		}
		seg = seg[i+len(part):]
	}
	return len(seg) >= len(last) && strings.HasSuffix(seg, last)
}

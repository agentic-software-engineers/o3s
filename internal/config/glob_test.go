package config_test

import (
	"testing"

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

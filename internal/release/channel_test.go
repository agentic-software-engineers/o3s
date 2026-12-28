package release_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/release"
)

// Each binary's name is its channel, with or without the .exe of a Windows program: o3s-rc follows release candidates,
// o3s-<version> stays, and o3s-latest or a plain o3s follows stable releases.
func TestChannelOfReadsTheBinarysName(t *testing.T) {
	tests := []struct {
		path    string
		channel release.Channel
		pinned  string
	}{
		{"/home/ubuntu/.local/bin/o3s-latest", release.Stable, ""},
		{"/home/ubuntu/.local/bin/o3s", release.Stable, ""},
		{"/home/ubuntu/.local/bin/o3s-rc", release.Candidates, ""},
		{"/home/ubuntu/.local/bin/o3s-" + fixture.Version, release.Pinned, fixture.Version},
		{"/home/ubuntu/.local/bin/o3s-" + fixture.NextCandidate, release.Pinned, fixture.NextCandidate},
		{"/home/ubuntu/AppData/Local/o3s/bin/o3s.exe", release.Stable, ""},
		{"/home/ubuntu/AppData/Local/o3s/bin/o3s-rc.exe", release.Candidates, ""},
		{"/home/ubuntu/AppData/Local/o3s/bin/o3s-" + fixture.Candidate + ".exe", release.Pinned, fixture.Candidate},
	}
	// Read every name
	for _, tt := range tests {
		channel, pinned := release.ChannelOf(tt.path)

		// Report a channel read otherwise
		if channel != tt.channel || pinned != tt.pinned {
			t.Errorf("ChannelOf(%s) = %v, %q, want %v, %q", tt.path, channel, pinned, tt.channel, tt.pinned)
		}
	}
}

// feed is a releases feed whose newest entry falls below the highest release, with a stable release above the latest
// one and a stray tag among them.
const feed = `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <entry><link rel="alternate" type="text/html" href="https://github.com/agentic-software-engineers/o3s/releases/tag/v1.2.0"/></entry>
  <entry><link rel="alternate" type="text/html" href="https://github.com/agentic-software-engineers/o3s/releases/tag/v1.0.0"/></entry>
  <entry><link rel="alternate" type="text/html" href="https://github.com/agentic-software-engineers/o3s/releases/tag/v1.1.0-rc.10"/></entry>
  <entry><link rel="alternate" type="text/html" href="https://github.com/agentic-software-engineers/o3s/releases/tag/v1.1.0-rc.2"/></entry>
  <entry><link rel="alternate" type="text/html" href="https://github.com/agentic-software-engineers/o3s/releases/tag/nightly"/></entry>
</feed>`

// aFeed serves the feed beside a releases page that redirects to the latest release given, and answers that it has
// none where the version stays empty.
func aFeed(t *testing.T, latest string) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /o3s/releases.atom", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(feed))
	})
	mux.HandleFunc("GET /o3s/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		// Answer that the page has no latest release where the test names none
		if latest == "" {
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, "/o3s/releases/tag/v"+latest, http.StatusFound)
	})
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	t.Setenv("O3S_RELEASES_URL", s.URL+"/o3s/releases")
}

// The newest release is the highest release candidate in the feed, ordered by semver whatever the feed's order, where
// it ranks above the latest release, and the latest release otherwise, so a stable release in the feed reaches the
// channel once it is the latest.
func TestNewestTakesCandidatesAndTheLatest(t *testing.T) {
	tests := []struct {
		latest string
		want   string
	}{
		{"1.0.0", "1.1.0-rc.10"},
		{"1.1.0", "1.1.0"},
		{"1.2.0", "1.2.0"},
	}
	// Read the channel beside every latest release
	for _, tt := range tests {
		aFeed(t, tt.latest)

		got, err := release.Newest(t.Context())

		// Require the candidate or the latest release, whichever ranks higher
		if err != nil || got != tt.want {
			t.Errorf("Newest() beside latest %s = %q, %v, want %s", tt.latest, got, err, tt.want)
		}
	}
}

// The newest release stays unknown while the latest release does, whatever the feed names.
func TestNewestNeedsTheLatest(t *testing.T) {
	aFeed(t, "")

	got, err := release.Newest(t.Context())

	// Require the failure of the latest release's lookup
	if err == nil {
		t.Errorf("Newest() = %q, want an error", got)
	}
}

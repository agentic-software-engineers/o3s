package menu

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/blocked"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// aBlockedHome is the home above with names the firewall refused, one of them a host the allowlist holds by now.
func aBlockedHome() Home {
	h := aHome
	h.Blocked = []blocked.Name{
		{Name: fixture.RefusedName, Attempts: 3, LastSeen: fixture.Now.Add(-2 * time.Hour)},
		{Name: fixture.NewHost, Attempts: 1, LastSeen: fixture.Now.Add(-90 * time.Second)},
		{Name: fixture.Host, Attempts: 5, LastSeen: fixture.Now.Add(-3 * 24 * time.Hour)},
	}
	return h
}

// The firewall's view lists the names the cage asked for and the firewall refused, each with how often and when it
// was last refused, to pick several of them at once, a name the allowlist holds by now left out.
func TestTheFirewallViewShowsTheNamesItRefused(t *testing.T) {
	q, _ := Next(aBlockedHome(), Answers{}.With("do", []string{"firewall"}))

	got := q.Tabs[2]

	// Require the refused names the allowlist lacks, with their attempts and when they were last seen
	want := []Option{
		{Value: fixture.RefusedName, Columns: []Cell{{Value: "3"}, {Value: "2h ago"}}},
		{Value: fixture.NewHost, Columns: []Cell{{Value: "1"}, {Value: "1m ago"}}},
	}
	if got.Name != "Blocked" || !got.Multi || !cmp.Equal(BlockedHeader, got.Header) {
		t.Errorf("tab = %q, multi %t, header %v, want Blocked, picked several at once, under %v", got.Name, got.Multi, got.Header, BlockedHeader)
	}
	if diff := cmp.Diff(want, got.Options); diff != "" {
		t.Errorf("Blocked (-want +got):\n%s", diff)
	}
}

// A home whose firewall refused nothing yet says where the names of the Blocked tab come from.
func TestAnEmptyBlockedTabSaysWhereItsNamesComeFrom(t *testing.T) {
	q, _ := Next(aHome, Answers{}.With("do", []string{"firewall"}))

	got := q.Tabs[2]

	// Require no name and a note in its place
	if len(got.Options) != 0 || got.Empty == "" {
		t.Errorf("Blocked = %v, empty note %q, want no name and a note", got.Options, got.Empty)
	}
}

// Names picked from the Blocked tab go through the questions of a new host and end in one command that allows them.
func TestNamesPickedFromTheBlockedTabAreAllowed(t *testing.T) {
	dialogs{
		{
			"two refused names on the HTTPS port for good",
			[][]string{{"firewall"}, {"Blocked", fixture.RefusedName, fixture.NewHost}, {port}, {always}, {none}, {yes}},
			[]string{"do", "view", "ports", "for", "secret", ReviewKey},
			[]Command{{Args: []string{"firewall", "add", fixture.RefusedName, fixture.NewHost, "--port", port, "--yes"}}},
		},
	}.check(t, aBlockedHome())
}

// The names the firewall refused stay refused until an entry or a wildcard of the allowlist holds them.
func TestARefusedNameStaysUnlistedUntilTheAllowlistHoldsIt(t *testing.T) {
	names := aBlockedHome().Blocked

	got := Unlisted(aHome.Hosts, names)

	// Require the names the allowlist lacks, in the record's order
	if diff := cmp.Diff(names[:2], got); diff != "" {
		t.Errorf("Unlisted() (-want +got):\n%s", diff)
	}
}

// The Blocked tab names the span the record keeps its names for.
func TestTheBlockedTabNamesTheSpanOfTheRecord(t *testing.T) {
	q, _ := Next(aHome, Answers{}.With("do", []string{"firewall"}))

	// Require the record's span in the tab's words
	if want := strconv.Itoa(blocked.SpanDays) + " days"; !strings.Contains(q.Tabs[2].About, want) {
		t.Errorf("About = %q, want it to name %q", q.Tabs[2].About, want)
	}
}

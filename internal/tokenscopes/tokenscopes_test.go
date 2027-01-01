package tokenscopes_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/tokenscopes"
)

// aRecord opens a record in a fresh folder under a clock the test moves, and hands back its file and the clock.
func aRecord(t *testing.T) (*tokenscopes.Record, string, *time.Time) {
	t.Helper()
	now := fixture.Now
	path := filepath.Join(t.TempDir(), tokenscopes.File)
	r, err := tokenscopes.Open(path, func() time.Time { return now })
	// Stop when the record fails to open
	if err != nil {
		t.Fatalf("Setup: Open = %v", err)
	}
	return r, path, &now
}

// The record keeps each secret's scopes as each host named them and since when, a header seen again keeping its time,
// a new one taking the moment it came, and a second host's beside the first's.
func TestTheRecordKeepsEachSecretsScopesSinceTheyCame(t *testing.T) {
	r, path, now := aRecord(t)
	first := fixture.Now

	// Note each secret's first scopes
	for _, note := range [][3]string{{fixture.Secret, fixture.Host, "repo, user"}, {fixture.OtherSecret, fixture.Host, "gist"}} {
		// Stop when a note fails to write
		if err := r.Note(note[0], note[1], note[2]); err != nil {
			t.Fatalf("Note = %v", err)
		}
	}
	*now = now.Add(time.Hour)
	again, changed := r.Note(fixture.Secret, fixture.Host, "repo, user"), r.Note(fixture.OtherSecret, fixture.Host, "gist, repo")
	beside := r.Note(fixture.Secret, fixture.OtherHost, "read")
	got, err := tokenscopes.Read(path)

	want := []tokenscopes.Seen{
		{Secret: fixture.Secret, Host: fixture.Host, Header: "repo, user", Since: first},
		{Secret: fixture.Secret, Host: fixture.OtherHost, Header: "read", Since: first.Add(time.Hour)},
		{Secret: fixture.OtherSecret, Host: fixture.Host, Header: "gist, repo", Since: first.Add(time.Hour)},
	}
	// Require the first time of a header seen again and the new time of a changed one
	if diff := cmp.Diff(want, got); again != nil || changed != nil || beside != nil || err != nil || diff != "" {
		t.Errorf("Note = %v, %v, %v, Read = %v, (-want +got):\n%s", again, changed, beside, err, diff)
	}
}

// A record yet to be written reads as none, and a new record goes on from the scopes its file holds.
func TestTheRecordGoesOnFromItsFile(t *testing.T) {
	r, path, _ := aRecord(t)
	before, _ := tokenscopes.Read(path)
	_ = r.Note(fixture.Secret, fixture.Host, "repo")

	again, err := tokenscopes.Open(path, func() time.Time { return fixture.Now.Add(time.Hour) })
	_ = again.Note(fixture.Secret, fixture.Host, "repo")
	got, _ := tokenscopes.Read(path)

	// Require none at first, then the first time kept across the opening
	if len(before) != 0 || err != nil || len(got) != 1 || !got[0].Since.Equal(fixture.Now) {
		t.Errorf("before %v, Open = %v, after %v", before, err, got)
	}
}

// The scopes read from the header's list, comma-separated as the forge writes it.
func TestTheScopesReadFromTheHeadersList(t *testing.T) {
	got := tokenscopes.Seen{Header: "repo, read:org,gist"}.Scopes()

	// Require every scope alone
	if want := []string{"repo", "read:org", "gist"}; !cmp.Equal(want, got) {
		t.Errorf("Scopes = %v, want %v", got, want)
	}
}

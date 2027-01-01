package blocked_test

import (
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/blocked"
)

// day is the start of the day the tests run on.
var day = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

// opened opens the record in a folder of the test's own, its clock standing at the time given, and closes it once the
// test ends.
func opened(t *testing.T, now *time.Time) (*blocked.Record, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), blocked.File)
	r, err := blocked.Open(path, func() time.Time { return *now })
	// Stop when the record fails to open
	if err != nil {
		t.Fatalf("Setup: blocked.Open() = %v", err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r, path
}

// Every name the record notes reads back once it closes, with how often and when it was last refused, the most
// recent first.
func TestTheRecordReadsBackEveryNameItNoted(t *testing.T) {
	now := day
	r, path := opened(t, &now)
	r.Note("example.org", day)
	r.Note("example.com", day.Add(time.Minute))
	r.Note("example.org", day.Add(2*time.Minute))
	r.Note("example.net", day.Add(time.Second))

	err := r.Close()
	got, readErr := blocked.Read(path, day.Add(time.Hour))

	// Require the names, the most recent first
	want := []blocked.Name{
		{Name: "example.org", Attempts: 2, LastSeen: day.Add(2 * time.Minute)},
		{Name: "example.com", Attempts: 1, LastSeen: day.Add(time.Minute)},
		{Name: "example.net", Attempts: 1, LastSeen: day.Add(time.Second)},
	}
	if err != nil || readErr != nil {
		t.Fatalf("Close() = %v, Read() = %v, want nil", err, readErr)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Read() (-want +got):\n%s", diff)
	}
}

// A name reads the same however the ask spelled it, its case and the root's dot aside.
func TestANameReadsAsOneHoweverItIsSpelled(t *testing.T) {
	now := day
	r, path := opened(t, &now)
	r.Note("Example.ORG.", day)
	r.Note("example.org", day.Add(time.Minute))

	_ = r.Close()
	got, err := blocked.Read(path, day)

	// Require one name with both asks
	want := []blocked.Name{{Name: "example.org", Attempts: 2, LastSeen: day.Add(time.Minute)}}
	if diff := cmp.Diff(want, got); err != nil || diff != "" {
		t.Errorf("Read() = %v, (-want +got):\n%s", err, diff)
	}
}

// A name last refused longer ago than the record keeps reads as gone, and leaves the file on its next write.
func TestANameRefusedLongerAgoThanTheSpanGoes(t *testing.T) {
	now := day
	r, path := opened(t, &now)
	r.Note("old.example", day)
	r.Note("new.example", day.Add(blocked.Span))

	_ = r.Close()
	got, err := blocked.Read(path, day.Add(blocked.Span+time.Minute))

	// Require the recent name alone
	want := []blocked.Name{{Name: "new.example", Attempts: 1, LastSeen: day.Add(blocked.Span)}}
	if diff := cmp.Diff(want, got); err != nil || diff != "" {
		t.Errorf("Read() = %v, (-want +got):\n%s", err, diff)
	}
}

// A home whose record is yet to be written reads no name.
func TestAMissingRecordReadsNoName(t *testing.T) {
	got, err := blocked.Read(filepath.Join(t.TempDir(), blocked.File), day)

	// Require no name and no error
	if err != nil || len(got) != 0 {
		t.Errorf("Read() = %v, %v, want no name", got, err)
	}
}

// A record opened again goes on counting from the names it wrote before.
func TestARecordOpenedAgainGoesOnCounting(t *testing.T) {
	now := day
	r, path := opened(t, &now)
	r.Note("example.org", day)
	_ = r.Close()
	again, err := blocked.Open(path, func() time.Time { return now })
	// Stop when the record fails to open again
	if err != nil {
		t.Fatalf("Setup: blocked.Open() again = %v", err)
	}
	again.Note("example.org", day.Add(time.Minute))

	_ = again.Close()
	got, readErr := blocked.Read(path, day)

	// Require the attempts of both openings
	want := []blocked.Name{{Name: "example.org", Attempts: 2, LastSeen: day.Add(time.Minute)}}
	if diff := cmp.Diff(want, got); readErr != nil || diff != "" {
		t.Errorf("Read() = %v, (-want +got):\n%s", readErr, diff)
	}
}

// The names a record notes reach its file a moment later while it stays open, in one write for every note of that
// moment, so a reader sees them without the record closing.
func TestNotedNamesReachTheFileWhileTheRecordStaysOpen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		now := day
		r, path := opened(t, &now)
		r.Note("example.org", day)
		r.Note("example.com", day)

		time.Sleep(blocked.WriteAfter)
		synctest.Wait()
		got, err := blocked.Read(path, day)

		// Require both names in the file
		if err != nil || len(got) != 2 {
			t.Errorf("Read() while open = %v, %v, want both names", got, err)
		}
	})
}

// A record whose file fails to read opens empty beside the error, so the firewall runs on and the next write
// replaces the file.
func TestARecordThatFailsToReadOpensEmpty(t *testing.T) {
	path := filepath.Join(t.TempDir(), blocked.File)
	_ = os.WriteFile(path, []byte("not json"), 0o600)

	r, err := blocked.Open(path, func() time.Time { return day })
	r.Note("example.org", day)
	closeErr := r.Close()
	got, readErr := blocked.Read(path, day)

	// Require the error of the old file, and the new name in its place
	want := []blocked.Name{{Name: "example.org", Attempts: 1, LastSeen: day}}
	if err == nil || closeErr != nil || readErr != nil {
		t.Errorf("Open() = %v, Close() = %v, Read() = %v, want the old file's error alone", err, closeErr, readErr)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Read() (-want +got):\n%s", diff)
	}
}

// A write that failed while the record stayed open leaves the close clean once the close's own write lands, so the
// close reports the file as it stands.
func TestACloseThatWritesReportsNoEarlierFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "state")
		path := filepath.Join(dir, blocked.File)
		r, _ := blocked.Open(path, func() time.Time { return day })
		r.Note("example.org", day)
		time.Sleep(blocked.WriteAfter)
		synctest.Wait()
		_ = os.Mkdir(dir, 0o700)

		err := r.Close()
		got, readErr := blocked.Read(path, day)

		// Require a clean close and the name in the file
		if err != nil || readErr != nil || len(got) != 1 {
			t.Errorf("Close() = %v, Read() = %v, %v, want a clean close and the name", err, got, readErr)
		}
	})
}

// The span the record keeps names for is a whole number of days, the one the screens name.
func TestTheSpanIsTheDaysTheScreensName(t *testing.T) {
	// Require the span in whole days
	if blocked.Span != time.Duration(blocked.SpanDays)*24*time.Hour {
		t.Errorf("Span = %v, want %d days", blocked.Span, blocked.SpanDays)
	}
}

// The record hands back the names refused at or after a time while their write still waits, the most recent first, so a
// command asks the host process what the firewall turned away while it ran.
func TestTheRecordHandsBackTheRefusalsSinceATime(t *testing.T) {
	now := day
	r, _ := opened(t, &now)
	r.Note("example.org", day)
	r.Note("example.com", day.Add(time.Minute))
	r.Note("example.net", day.Add(2*time.Minute))

	got := r.Since(day.Add(time.Minute))

	want := []blocked.Name{
		{Name: "example.net", Attempts: 1, LastSeen: day.Add(2 * time.Minute)},
		{Name: "example.com", Attempts: 1, LastSeen: day.Add(time.Minute)},
	}
	// Require the names refused since the time, the most recent first
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Since() (-want +got):\n%s", diff)
	}
}

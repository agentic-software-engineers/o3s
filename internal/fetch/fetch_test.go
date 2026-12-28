package fetch_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fetch"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/report"
)

// sum is the checksum of a text, as a pin names it.
func sum(text string) string {
	h := sha256.Sum256([]byte(text))
	return hex.EncodeToString(h[:])
}

// serving answers every request with a body, for as long as the test runs.
func serving(t *testing.T, body string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// A download that matches its checksum lands whole at its place.
func TestFileWritesADownloadThatMatches(t *testing.T) {
	url := serving(t, fixture.Message)
	dst := filepath.Join(t.TempDir(), fixture.Feature)

	err := fetch.File(t.Context(), url, sum(fixture.Message), dst)

	got, _ := os.ReadFile(dst)
	// Require the whole download in place
	if err != nil || string(got) != fixture.Message {
		t.Errorf("File() = %v, wrote %q, want %q", err, got, fixture.Message)
	}
}

// A download that differs from its checksum is turned away and leaves the folder as it was.
func TestFileRejectsAWrongChecksumAndLeavesNothing(t *testing.T) {
	url := serving(t, fixture.Message)
	dir := t.TempDir()

	err := fetch.File(t.Context(), url, sum(fixture.Reply), filepath.Join(dir, fixture.Feature))

	left, _ := os.ReadDir(dir)
	// Require the checksum's failure and an empty folder
	if !errors.Is(err, fetch.ErrChecksum) || len(left) != 0 {
		t.Errorf("File() = %v, left %d files, want ErrChecksum and none", err, len(left))
	}
}

// A download the server lacks is turned away and leaves the folder as it was.
func TestFileRejectsAMissingDownload(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	dir := t.TempDir()

	err := fetch.File(t.Context(), srv.URL, sum(fixture.Message), filepath.Join(dir, fixture.Feature))

	left, _ := os.ReadDir(dir)
	// Require a failure and an empty folder
	if err == nil || len(left) != 0 {
		t.Errorf("File() = %v, left %d files, want a failure and none", err, len(left))
	}
}

// A checksum file reads as the checksum its first field names.
func TestChecksumReadsTheFirstField(t *testing.T) {
	url := serving(t, sum(fixture.Message)+"  "+fixture.Feature+"\n")

	got, err := fetch.Checksum(t.Context(), url)

	// Require the checksum alone
	if err != nil || got != sum(fixture.Message) {
		t.Errorf("Checksum() = %q, %v, want %q", got, err, sum(fixture.Message))
	}
}

// A file's address names its path with forward slashes after the scheme's root, as a path that names its volume
// does on Windows.
func TestFileURLNamesTheFilesPath(t *testing.T) {
	got := fetch.FileURL(filepath.FromSlash(fixture.LogFile))

	// Require the address of the file's path
	if want := "file://" + fixture.LogFile; got != want {
		t.Errorf("FileURL() = %q, want %q", got, want)
	}
}

// A file address stands in for a download, read from the local disk.
func TestFileReadsAFileAddress(t *testing.T) {
	src := filepath.Join(t.TempDir(), fixture.Feature)
	_ = os.WriteFile(src, []byte(fixture.Message), 0o600)
	dst := filepath.Join(t.TempDir(), fixture.Feature)

	err := fetch.File(t.Context(), fetch.FileURL(src), sum(fixture.Message), dst)

	got, _ := os.ReadFile(dst)
	// Require the file's content in place
	if err != nil || string(got) != fixture.Message {
		t.Errorf("File() = %v, wrote %q, want %q", err, got, fixture.Message)
	}
}

// A checksum list reads as the checksum of the file it names, past the lines of other files.
func TestChecksumOfReadsTheLineOfTheFile(t *testing.T) {
	url := serving(t, sum(fixture.Reply)+"  "+fixture.OtherFeature+"\n"+sum(fixture.Message)+"  "+fixture.Feature+"\n")

	got, err := fetch.ChecksumOf(t.Context(), url, fixture.Feature)

	// Require the file's checksum alone
	if err != nil || got != sum(fixture.Message) {
		t.Errorf("ChecksumOf() = %q, %v, want %q", got, err, sum(fixture.Message))
	}
}

// A checksum list that leaves the file out is turned away.
func TestChecksumOfTurnsAwayAListWithoutTheFile(t *testing.T) {
	url := serving(t, sum(fixture.Reply)+"  "+fixture.OtherFeature+"\n")

	_, err := fetch.ChecksumOf(t.Context(), url, fixture.Feature)

	// Require a failure
	if err == nil {
		t.Error("ChecksumOf() = nil, want a failure for a list without the file")
	}
}

// A download moves the step that runs on by its bytes, towards the size the server names.
func TestFileMovesTheRunningStepOnByItsBytes(t *testing.T) {
	url := serving(t, fixture.Message)
	var events []report.Event
	r := report.New(func(e report.Event) { events = append(events, e) }, func() {})
	r.Start(fixture.StepKey, fixture.StepTitle)

	err := fetch.File(report.WithReporter(t.Context(), r), url, sum(fixture.Message), filepath.Join(t.TempDir(), fixture.Feature))

	var b report.Board
	// Take every event onto a board
	for _, e := range events {
		b = b.Apply(e)
	}
	row := b.Rows()[0]
	// Require the size and every byte counted
	if err != nil || row.Total != int64(len(fixture.Message)) || row.Count != row.Total || row.Unit != report.Bytes {
		t.Errorf("File() = %v, row = %+v, want %d bytes of %d", err, row, len(fixture.Message), len(fixture.Message))
	}
}

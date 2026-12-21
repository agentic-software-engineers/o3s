package oom_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/oom"
)

// quiet is how long a test waits to see that no further kill arrives.
const quiet = 300 * time.Millisecond

// hierarchy is a fake cgroup root whose memory.events files a test writes the way the kernel counts.
type hierarchy struct {
	t    *testing.T
	root string
	mu   sync.Mutex
	cage string
}

// aHierarchy makes a fake cgroup root with each cgroup's memory.events at zero.
func aHierarchy(t *testing.T, cgroups ...string) *hierarchy {
	t.Helper()
	h := &hierarchy{t: t, root: t.TempDir()}
	// Make each cgroup with its counts at zero
	for _, c := range cgroups {
		h.mkdir(c)
	}
	return h
}

// mkdir makes a cgroup with its counts at zero.
func (h *hierarchy) mkdir(cgroup string) {
	h.t.Helper()
	// Stop when the cgroup fails to appear
	if err := os.MkdirAll(filepath.Join(h.root, cgroup), 0o700); err != nil {
		h.t.Fatalf("Setup: %v", err)
	}
	h.set(cgroup, 0, 0)
}

// appear makes a top-level cgroup whole beside the root and moves it in, so it shows below the root with its counts at
// zero, the way the kernel makes a cgroup with its files.
func (h *hierarchy) appear(cgroup string) {
	h.t.Helper()
	staging := filepath.Join(h.root, "..", filepath.Base(h.root)+"-staging")
	full := &hierarchy{t: h.t, root: staging}
	full.mkdir(cgroup)
	h.t.Cleanup(func() { _ = os.RemoveAll(staging) })
	// Stop when the cgroup fails to move in
	if err := os.Rename(filepath.Join(staging, cgroup), filepath.Join(h.root, cgroup)); err != nil {
		h.t.Fatalf("Setup: %v", err)
	}
}

// set writes a cgroup's limit and kill counts at a fixed width, so a read sees the old counts or the new ones whole.
func (h *hierarchy) set(cgroup string, ooms, kills int) {
	h.t.Helper()
	file := fmt.Sprintf("low 0\nhigh 0\nmax %010d\noom %010d\noom_kill %010d\noom_group_kill 0\nsock_throttled 0\n", ooms, ooms, kills)
	f, err := os.OpenFile(filepath.Join(h.root, cgroup, "memory.events"), os.O_WRONLY|os.O_CREATE, 0o600)
	// Stop when the file fails to open
	if err != nil {
		h.t.Fatalf("Setup: %v", err)
	}
	defer f.Close()
	// Stop when the counts fail to write in one write over the same length, as the kernel shows the file whole
	if _, err := f.WriteAt([]byte(file), 0); err != nil {
		h.t.Fatalf("Setup: %v", err)
	}
}

// runCage has the watch find the cage from now on.
func (h *hierarchy) runCage() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.cage = cageCgroup
}

// findCage names the cage's cgroup, as the watcher asks for it.
func (h *hierarchy) findCage(context.Context) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.cage, nil
}

// watching runs a watcher on the hierarchy, of the whole system or of the cage alone, until the test ends, once it has read every count it starts from, and
// hands back the kills it reports.
func watching(t *testing.T, h *hierarchy, system bool) <-chan oom.Kill {
	t.Helper()
	ready := make(chan struct{})
	kills := make(chan oom.Kill, 16)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		w := oom.Watcher{Root: h.root, System: system, Cage: h.findCage, Started: func() { close(ready) }}
		done <- w.Watch(ctx, func(k oom.Kill) { kills <- k })
	}()
	t.Cleanup(func() {
		cancel()
		// Report a watch that ends in a failure
		if err := <-done; err != nil {
			t.Errorf("Watch() = %v, want a clean end", err)
		}
	})
	// Wait for the watch to start, or stop when it fails first
	select {
	case <-ready:
	case err := <-done:
		t.Fatalf("Watch() = %v before it started", err)
	case <-time.After(within):
		t.Fatalf("the watch is yet to start after %s", within)
	}
	return kills
}

// collect takes n kills and then waits a while for any further one.
func collect(t *testing.T, kills <-chan oom.Kill, n int) []oom.Kill {
	t.Helper()
	got := make([]oom.Kill, 0, n)
	// Take the kills the test expects
	for range n {
		got = append(got, receive(t, kills))
	}
	// Take any further kill that arrives while the hierarchy stays quiet
	for {
		// Take a further kill, or hand back the kills once the hierarchy stays quiet
		select {
		case k := <-kills:
			got = append(got, k)
		case <-time.After(quiet):
			return got
		}
	}
}

// A kill in the cage under a limit above it reads as the limit's, and the kills before the watch stay unreported.
func TestWatchReadsALimitAboveTheCage(t *testing.T) {
	h := aHierarchy(t, systemCgroup, cageCgroup, userCgroup)
	h.set(cageCgroup, 1, 1)
	h.set(systemCgroup, 1, 1)
	h.runCage()
	kills := watching(t, h, true)

	h.set(systemCgroup, 2, 1)
	h.set(cageCgroup, 1, 2)
	h.set(systemCgroup, 2, 2)

	want := []oom.Kill{{Cgroup: cageCgroup, Cause: oom.CageLimit, Count: 1}}
	// Require the cage's new kill alone, by the limit above it
	if diff := cmp.Diff(want, collect(t, kills, 1)); diff != "" {
		t.Errorf("kills (-want +got):\n%s", diff)
	}
}

// A watch of the whole system reports a kill outside the cage by its top-level cgroup, beside the cage's own kill in the
// same one, and a top-level cgroup that appears while it watches.
func TestWatchOfTheSystemReportsKillsOutsideTheCage(t *testing.T) {
	h := aHierarchy(t, systemCgroup, cageCgroup, userCgroup)
	h.runCage()
	kills := watching(t, h, true)

	h.set(cageCgroup, 0, 1)
	h.set(systemCgroup, 0, 3)
	h.appear(machineCgroup)
	h.set(machineCgroup, 0, 1)

	want := []oom.Kill{
		{Cgroup: machineCgroup, Cause: oom.Elsewhere, Count: 1},
		{Cgroup: cageCgroup, Cause: oom.VMPressure, Count: 1},
		{Cgroup: systemCgroup, Cause: oom.Elsewhere, Count: 2},
	}
	// Require each cgroup's kills once, whichever read takes them first
	if diff := cmp.Diff(want, collect(t, kills, 3), sortedKills); diff != "" {
		t.Errorf("kills (-want +got):\n%s", diff)
	}
}

// A watch of the cage alone, as a home without its VM runs, reports the cage's kills and none outside it.
func TestWatchOfTheCageAloneReportsTheCage(t *testing.T) {
	h := aHierarchy(t, systemCgroup, cageCgroup, userCgroup)
	h.runCage()
	kills := watching(t, h, false)

	h.set(userCgroup, 0, 2)
	h.set(cageCgroup, 1, 1)
	h.set(systemCgroup, 1, 2)

	want := []oom.Kill{{Cgroup: cageCgroup, Cause: oom.CageLimit, Count: 1}}
	// Require the cage's kill alone
	if diff := cmp.Diff(want, collect(t, kills, 1)); diff != "" {
		t.Errorf("kills (-want +got):\n%s", diff)
	}
}

// sortedKills compares lists of kills whatever their order.
var sortedKills = cmp.Transformer("sorted", func(in []oom.Kill) []oom.Kill {
	out := append([]oom.Kill(nil), in...)
	// Order the kills by their cgroups
	for i := range out {
		// Compare the kill with every one after it
		for j := i + 1; j < len(out); j++ {
			// Move the earlier cgroup forward
			if out[j].Cgroup < out[i].Cgroup {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
})

// lines is a reader's end of a stream that hands each line on as it arrives, while the test still has room for it.
type lines chan string

// Write hands each line on, and lets a line go once the test has stopped reading.
func (l lines) Write(p []byte) (int, error) {
	// Hand on each line the write holds
	for line := range strings.Lines(string(p)) {
		// Let the line go where the test has no room left
		select {
		case l <- line:
		default:
		}
	}
	return len(p), nil
}

// The stream opens with the counts the watch starts from, then carries the counts at every change of a kill count as
// one JSON line each, with an empty line at every beat between them.
func TestStreamWritesTheCountsAtTheStartAndAtEveryKill(t *testing.T) {
	h := aHierarchy(t, systemCgroup, cageCgroup)
	h.runCage()
	out := make(lines, 64)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- oom.Watcher{Root: h.root, Cage: h.findCage}.Stream(ctx, out, 10*time.Millisecond) }()
	first := next(t, out)

	h.set(cageCgroup, 1, 1)
	h.set(systemCgroup, 1, 1)
	want := `{"cage":"` + cageCgroup + `","chain":[{"path":"` + cageCgroup + `","oom":1,"oom_kill":1},{"path":"` + systemCgroup + `","oom":1,"oom_kill":1}]}` + "\n"
	got := next(t, out)
	// Read past the beats and the counts of a kill half read to the counts after it
	for got != want {
		got = next(t, out)
	}
	cancel()

	start := `{"cage":"` + cageCgroup + `","chain":[{"path":"` + cageCgroup + `","oom":0,"oom_kill":0},{"path":"` + systemCgroup + `","oom":0,"oom_kill":0}]}` + "\n"
	// Require the counts the watch starts from as the first line
	if first != start {
		t.Errorf("first line %q, want %q", first, start)
	}
	// Require a clean end once the caller stops
	if err := <-done; err != nil {
		t.Errorf("Stream() = %v, want a clean end", err)
	}
}

// next takes the stream's next line.
func next(t *testing.T, out lines) string {
	t.Helper()
	// Take the next line, or stop once the wait runs out
	select {
	case line := <-out:
		return line
	case <-time.After(within):
		t.Fatalf("no line within %s", within)
		return ""
	}
}

// gone is a reader that has left, whose every write fails.
type gone struct{}

// Write fails as a pipe whose reader has left.
func (gone) Write([]byte) (int, error) { return 0, os.ErrClosed }

// A stream whose reader has gone ends at its first write with that failure.
func TestStreamEndsOnceItsReaderHasGone(t *testing.T) {
	h := aHierarchy(t, systemCgroup)

	err := oom.Watcher{Root: h.root}.Stream(t.Context(), gone{}, time.Millisecond)

	// Require the failed write as the stream's end
	if !errors.Is(err, os.ErrClosed) {
		t.Errorf("Stream() = %v, want os.ErrClosed", err)
	}
}

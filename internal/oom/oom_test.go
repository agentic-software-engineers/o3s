package oom_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/oom"
)

// within is how long a test waits for a kill to arrive.
const within = 5 * time.Second

// The cgroups a test names, the way systemd lays out the hierarchy.
const (
	cageCgroup    = "system.slice/docker-0123456789abcdef.scope"
	otherCage     = "system.slice/docker-fedcba9876543210.scope"
	systemCgroup  = "system.slice"
	userCgroup    = "user.slice"
	machineCgroup = "machine.slice"
)

// A memory.events file reads as its limit and kill counts, every other field passed over.
func TestParseEventsReadsTheLimitAndKillCounts(t *testing.T) {
	file := "low 0\nhigh 4\nmax 12\noom 3\noom_kill 5\noom_group_kill 0\nsock_throttled 0\n"

	got, err := oom.ParseEvents([]byte(file))

	// Require the two counts the watcher reads
	if want := (oom.Counters{OOM: 3, Kills: 5}); err != nil || got != want {
		t.Errorf("ParseEvents() = %+v, %v, want %+v", got, err, want)
	}
}

// A process's cgroup entry names its cgroup in the unified hierarchy, relative to the root.
func TestParseCgroupNamesTheUnifiedCgroup(t *testing.T) {
	entry := "0::/" + cageCgroup + "\n"

	got, err := oom.ParseCgroup([]byte(entry))

	// Require the path below the root
	if err != nil || got != cageCgroup {
		t.Errorf("ParseCgroup() = %q, %v, want %q", got, err, cageCgroup)
	}
}

// A process's cgroup entry without the unified hierarchy names no cgroup.
func TestParseCgroupRefusesAnEntryWithoutTheUnifiedHierarchy(t *testing.T) {
	entry := "1:name=systemd:/" + systemCgroup + "\n"

	_, err := oom.ParseCgroup([]byte(entry))

	// Require the missing cgroup by its error
	if !errors.Is(err, oom.ErrNoCgroup) {
		t.Errorf("ParseCgroup() = %v, want ErrNoCgroup", err)
	}
}

// Each kill logs one warning that names its cause, its cgroup and how many processes it ended.
func TestLogWarnsOnceAKill(t *testing.T) {
	var out bytes.Buffer
	report := oom.Log(slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{ReplaceAttr: noTime})))

	report(oom.Kill{Cgroup: cageCgroup, Cause: oom.CageLimit, Count: 1})
	report(oom.Kill{Cgroup: cageCgroup, Cause: oom.VMPressure, Count: 1})
	report(oom.Kill{Cgroup: systemCgroup, Cause: oom.Elsewhere, Count: 2})

	want := `level=WARN msg="out-of-memory kill in the cage at a memory limit" cgroup=` + cageCgroup + ` cause=cage-limit processes=1` + "\n" +
		`level=WARN msg="out-of-memory kill in the cage while the system ran short of memory" cgroup=` + cageCgroup + ` cause=vm-pressure processes=1` + "\n" +
		`level=WARN msg="out-of-memory kill outside the cage" cgroup=` + systemCgroup + ` cause=elsewhere processes=2` + "\n"
	// Require one warning for each kill
	if diff := cmp.Diff(want, out.String()); diff != "" {
		t.Errorf("log (-want +got):\n%s", diff)
	}
}

// noTime drops the time from a log line, so the line reads the same on every run.
func noTime(_ []string, a slog.Attr) slog.Attr {
	// Drop the time alone
	if a.Key == slog.TimeKey {
		return slog.Attr{}
	}
	return a
}

// cageAt is a snapshot whose cage has the counts given, its top-level cgroup the cage's counts plus the outside ones,
// and the user's cgroup the counts given.
func cageAt(cage, system, outside, user oom.Counters) oom.Snapshot {
	top := oom.Counters{OOM: system.OOM + cage.OOM, Kills: cage.Kills + outside.Kills}
	return oom.Snapshot{
		Tops:  map[string]oom.Counters{systemCgroup: top, userCgroup: user},
		Cage:  cageCgroup,
		Chain: []oom.Level{{Path: cageCgroup, Counters: cage}, {Path: systemCgroup, Counters: top}},
	}
}

// kills feeds the tracker every snapshot in turn and hands back the kills of the last one.
func kills(snaps ...oom.Snapshot) []oom.Kill {
	var t oom.Tracker
	var got []oom.Kill
	// Feed each snapshot in turn
	for _, s := range snaps {
		got = t.Update(s)
	}
	return got
}

// The tracker starts from its first snapshot, so the kills before it stay unreported.
func TestTrackerStartsFromItsFirstSnapshot(t *testing.T) {
	first := cageAt(oom.Counters{OOM: 2, Kills: 2}, oom.Counters{}, oom.Counters{Kills: 1}, oom.Counters{Kills: 1})

	got := kills(first)

	// Require no kill
	if len(got) != 0 {
		t.Errorf("Update() = %+v, want no kill", got)
	}
}

// Each change of the counts reports what set the kills off: a limit the cage lives under, its own or one above it, the
// system's shortage, or a process outside the cage, and a limit kill beside a shortage kill in one read counts as one of
// each.
func TestTrackerTellsTheCauseOfEachKill(t *testing.T) {
	start := cageAt(oom.Counters{OOM: 1, Kills: 1}, oom.Counters{}, oom.Counters{}, oom.Counters{})
	// Read the kills after every change of the counts
	for _, tc := range []struct {
		name string
		next oom.Snapshot
		want []oom.Kill
	}{
		{"the cage's own limit", cageAt(oom.Counters{OOM: 2, Kills: 2}, oom.Counters{}, oom.Counters{}, oom.Counters{}),
			[]oom.Kill{{Cgroup: cageCgroup, Cause: oom.CageLimit, Count: 1}}},
		{"a limit above the cage", cageAt(oom.Counters{OOM: 1, Kills: 2}, oom.Counters{OOM: 1}, oom.Counters{}, oom.Counters{}),
			[]oom.Kill{{Cgroup: cageCgroup, Cause: oom.CageLimit, Count: 1}}},
		{"the system's shortage", cageAt(oom.Counters{OOM: 1, Kills: 2}, oom.Counters{}, oom.Counters{}, oom.Counters{}),
			[]oom.Kill{{Cgroup: cageCgroup, Cause: oom.VMPressure, Count: 1}}},
		{"a limit and a shortage at once", cageAt(oom.Counters{OOM: 2, Kills: 3}, oom.Counters{}, oom.Counters{}, oom.Counters{}),
			[]oom.Kill{{Cgroup: cageCgroup, Cause: oom.CageLimit, Count: 1}, {Cgroup: cageCgroup, Cause: oom.VMPressure, Count: 1}}},
		{"outside the cage", cageAt(oom.Counters{OOM: 1, Kills: 1}, oom.Counters{}, oom.Counters{Kills: 2}, oom.Counters{Kills: 1}),
			[]oom.Kill{{Cgroup: systemCgroup, Cause: oom.Elsewhere, Count: 2}, {Cgroup: userCgroup, Cause: oom.Elsewhere, Count: 1}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := kills(start, tc.next)

			// Require the kills with their causes
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("Update() (-want +got):\n%s", diff)
			}
		})
	}
}

// A cage read ahead of its parent counts its kill once, and the parent's later read adds no kill outside the cage.
func TestTrackerCountsACageReadAheadOfItsParentOnce(t *testing.T) {
	start := cageAt(oom.Counters{}, oom.Counters{}, oom.Counters{}, oom.Counters{})
	ahead := start
	ahead.Chain = []oom.Level{{Path: cageCgroup, Kills: 1}, start.Chain[1]}
	settled := cageAt(oom.Counters{Kills: 1}, oom.Counters{}, oom.Counters{}, oom.Counters{})
	var tr oom.Tracker
	_ = tr.Update(start)

	got := append(tr.Update(ahead), tr.Update(settled)...)

	want := []oom.Kill{{Cgroup: cageCgroup, Cause: oom.VMPressure, Count: 1}}
	// Require the cage's kill once
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Update() (-want +got):\n%s", diff)
	}
}

// A cage that takes another's place counts its kills from zero, and the kills of the cage before it stay inside the cage.
func TestTrackerCountsANewCageFromZero(t *testing.T) {
	start := cageAt(oom.Counters{OOM: 4, Kills: 4}, oom.Counters{}, oom.Counters{}, oom.Counters{})
	next := oom.Snapshot{
		Tops:  map[string]oom.Counters{systemCgroup: {OOM: 5, Kills: 5}, userCgroup: {}},
		Cage:  otherCage,
		Chain: []oom.Level{{Path: otherCage, OOM: 1, Kills: 1}, {Path: systemCgroup, OOM: 5, Kills: 5}},
	}

	got := kills(start, next)

	want := []oom.Kill{{Cgroup: otherCage, Cause: oom.CageLimit, Count: 1}}
	// Require the new cage's kill alone
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Update() (-want +got):\n%s", diff)
	}
}

// A top-level cgroup that appears counts its kills from zero.
func TestTrackerCountsANewTopLevelCgroupFromZero(t *testing.T) {
	start := oom.Snapshot{Tops: map[string]oom.Counters{systemCgroup: {}}}
	next := oom.Snapshot{Tops: map[string]oom.Counters{systemCgroup: {}, machineCgroup: {Kills: 2}}}

	got := kills(start, next)

	want := []oom.Kill{{Cgroup: machineCgroup, Cause: oom.Elsewhere, Count: 2}}
	// Require the new cgroup's kills
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Update() (-want +got):\n%s", diff)
	}
}

// A snapshot of the cage alone, as a home without its VM takes, reports the cage's kills and none outside it.
func TestTrackerOfTheCageAloneReportsTheCage(t *testing.T) {
	start := cageAt(oom.Counters{}, oom.Counters{}, oom.Counters{}, oom.Counters{})
	start.Tops = nil
	next := cageAt(oom.Counters{OOM: 1, Kills: 1}, oom.Counters{}, oom.Counters{Kills: 3}, oom.Counters{Kills: 3})
	next.Tops = nil

	got := kills(start, next)

	want := []oom.Kill{{Cgroup: cageCgroup, Cause: oom.CageLimit, Count: 1}}
	// Require the cage's kill alone
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Update() (-want +got):\n%s", diff)
	}
}

// line is a snapshot as one line of the watch's stream.
func line(t *testing.T, s oom.Snapshot) string {
	t.Helper()
	b, err := json.Marshal(s)
	// Stop when the snapshot fails to write
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return string(b) + "\n"
}

// runs is a fake watch in the VM: each run streams the next batch of lines and ends, and the run after the last batch
// stays silent until the caller stops it.
type runs struct {
	mu      sync.Mutex
	batches []string
	count   int
	// second closes once the second run starts, where the test asks for it.
	second chan struct{}
}

// run streams the next batch and ends, or waits for the caller to stop once every batch has gone.
func (r *runs) run(ctx context.Context, out io.Writer) error {
	r.mu.Lock()
	r.count++
	// Tell the test the second run started, where it asks
	if r.count == 2 && r.second != nil {
		close(r.second)
	}
	// Stay silent until the caller stops the run once every batch has gone
	if len(r.batches) == 0 {
		r.mu.Unlock()
		<-ctx.Done()
		return ctx.Err()
	}
	batch := r.batches[0]
	r.batches = r.batches[1:]
	r.mu.Unlock()
	_, err := io.WriteString(out, batch)
	return err
}

// started reports how many runs started.
func (r *runs) started() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.count
}

// The host follows the watch through every end of its connection and carries its last counts into the next run, so the
// first snapshot of each run reports the kills while the connection was down.
func TestFollowReportsTheKillsWhileTheConnectionWasDown(t *testing.T) {
	zero := cageAt(oom.Counters{}, oom.Counters{}, oom.Counters{}, oom.Counters{})
	one := cageAt(oom.Counters{OOM: 1, Kills: 1}, oom.Counters{}, oom.Counters{}, oom.Counters{})
	down := cageAt(oom.Counters{OOM: 1, Kills: 1}, oom.Counters{}, oom.Counters{}, oom.Counters{Kills: 2})
	r := &runs{batches: []string{line(t, zero) + line(t, one), "a line from the shell\n", line(t, down)}}
	got := make(chan oom.Kill, 4)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)
		oom.Follow(ctx, r.run, func(k oom.Kill) { got <- k }, within)
	}()
	kills := []oom.Kill{receive(t, got), receive(t, got)}
	cancel()
	<-done

	want := []oom.Kill{
		{Cgroup: cageCgroup, Cause: oom.CageLimit, Count: 1},
		{Cgroup: userCgroup, Cause: oom.Elsewhere, Count: 2},
	}
	// Require the kill of the first run and the kills while the connection was down, each once
	if diff := cmp.Diff(want, kills); diff != "" || r.started() < 3 {
		t.Errorf("kills (-want +got):\n%s\nruns %d, want at least 3", diff, r.started())
	}
}

// The host ends a run whose stream stays silent past the while it allows, and runs the watch again.
func TestFollowRunsASilentWatchAgain(t *testing.T) {
	second := make(chan struct{})
	r := &runs{second: second}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)
		oom.Follow(ctx, r.run, func(oom.Kill) {}, 10*time.Millisecond)
	}()
	var again bool
	// Wait for the run after the silent one, or note that it stays away
	select {
	case <-second:
		again = true
	case <-time.After(within):
	}
	cancel()
	<-done

	// Require a run after the silent one
	if !again {
		t.Errorf("runs %d after %s, want a second run once the first stays silent", r.started(), within)
	}
}

// receive waits for the next kill.
func receive(t *testing.T, kills <-chan oom.Kill) oom.Kill {
	t.Helper()
	// Take the next kill, or stop once the wait runs out
	select {
	case k := <-kills:
		return k
	case <-time.After(within):
		t.Fatalf("no kill within %s", within)
		return oom.Kill{}
	}
}

// The host stops following once its caller stops, while the watch still runs.
func TestFollowStopsWithItsCaller(t *testing.T) {
	r := &runs{}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		oom.Follow(ctx, r.run, func(oom.Kill) {}, within)
	}()

	cancel()

	// Require the follow to end, or name it still running
	select {
	case <-done:
	case <-time.After(within):
		t.Errorf("Follow still runs %s after its caller stopped", within)
	}
}

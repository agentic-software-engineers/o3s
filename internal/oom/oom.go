// Package oom reports the out-of-memory kills of a home: a watcher reads the kernel's memory events of the cgroups, a
// tracker turns the counts it reads into kills the way systemd turns a unit's counts into reports, and the host follows
// a watcher inside the VM through the VM's shell, carrying its last counts from one connection to the next.
package oom

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Cause names what set an out-of-memory kill off, and where the process it ended lived.
type Cause string

// The causes the watcher tells apart.
const (
	// CageLimit is a kill in the cage after a memory limit the cage lives under ran out: its own, one within it, or one of
	// a cgroup above it.
	CageLimit Cause = "cage-limit"
	// VMPressure is a kill in the cage after the system as a whole, such as the home's VM, ran short of memory.
	VMPressure Cause = "vm-pressure"
	// Elsewhere is a kill of a process outside the cage, in the top-level cgroup the kill names.
	Elsewhere Cause = "elsewhere"
)

// Kill is one or more processes the kernel's out-of-memory killer ended in one cgroup, for one cause, between two reads.
type Kill struct {
	// Cgroup is the cgroup the processes lived in, relative to the cgroup root: the cage's own, or a top-level one.
	Cgroup string `json:"cgroup"`
	// Cause names what set the kill off.
	Cause Cause `json:"cause"`
	// Count is how many processes the kernel ended.
	Count uint64 `json:"count"`
}

// Counters are the two fields of a cgroup's memory.events the watcher reads.
type Counters struct {
	// OOM counts the times the cgroup or one below it reached a memory limit with the killer as the way out.
	OOM uint64 `json:"oom"`
	// Kills counts the processes of the cgroup and the ones below it any out-of-memory killer ended.
	Kills uint64 `json:"oom_kill"`
}

// ParseEvents reads the oom and oom_kill fields of a memory.events file, a flat-keyed file of one key and value a line.
func ParseEvents(b []byte) (Counters, error) {
	var c Counters
	// Read each line's key and value
	for line := range bytes.Lines(b) {
		key, value, ok := bytes.Cut(bytes.TrimSpace(line), []byte(" "))
		// Pass over a line that lacks a value
		if !ok {
			continue
		}
		var field *uint64
		// Keep the two fields the watcher reads
		switch string(key) {
		case "oom":
			field = &c.OOM
		case "oom_kill":
			field = &c.Kills
		default:
			continue
		}
		n, err := strconv.ParseUint(string(value), 10, 64)
		// Hand back a value that fails to read as a count
		if err != nil {
			return Counters{}, fmt.Errorf("memory.events %s: %w", key, err)
		}
		*field = n
	}
	return c, nil
}

// ErrNoCgroup reports a process entry that names no cgroup in the unified hierarchy.
var ErrNoCgroup = errors.New("no cgroup in the unified hierarchy")

// ParseCgroup names the cgroup a process's cgroup entry in /proc gives it in the unified hierarchy, relative to the
// cgroup root.
func ParseCgroup(b []byte) (string, error) {
	// Find the unified hierarchy's line among the entry's lines
	for line := range bytes.Lines(b) {
		// Take the path of the unified hierarchy's line
		if rest, ok := bytes.CutPrefix(bytes.TrimSpace(line), []byte("0::/")); ok {
			return string(rest), nil
		}
	}
	return "", ErrNoCgroup
}

// messages are the log's words for each cause.
var messages = map[Cause]string{
	CageLimit:  "out-of-memory kill in the cage at a memory limit",
	VMPressure: "out-of-memory kill in the cage while the system ran short of memory",
	Elsewhere:  "out-of-memory kill outside the cage",
}

// Log hands back a report that writes each kill to the log as a warning, naming its cgroup, its cause and how many
// processes the kernel ended.
func Log(log *slog.Logger) func(Kill) {
	return func(k Kill) {
		msg, ok := messages[k.Cause]
		// Name a cause outside the known set by its own word
		if !ok {
			msg = "out-of-memory kill"
		}
		log.Warn(msg, "cgroup", k.Cgroup, "cause", string(k.Cause), "processes", k.Count)
	}
}

// Level is one cgroup on the cage's way up to its top-level cgroup, with its counts.
type Level struct {
	// Path is the cgroup relative to the cgroup root.
	Path string `json:"path"`
	Counters
}

// Snapshot is one read of the counts a tracker turns into kills.
type Snapshot struct {
	// Tops are the counts of every top-level cgroup, read first, where the watch reports kills anywhere in the system.
	Tops map[string]Counters `json:"tops,omitempty"`
	// Cage is the cage's cgroup, empty while no cage runs.
	Cage string `json:"cage,omitempty"`
	// Chain holds the counts of the cage and of each cgroup above it up to its top-level cgroup, in that order, read
	// after the top-level cgroups and the cage before its parents. The kernel counts a limit's event on the limited
	// cgroup and its parents before it counts the kill, so the chain shows every limit behind the kills it shows.
	Chain []Level `json:"chain,omitempty"`
}

// Tracker turns each snapshot into the kills since the one before, like systemd's last kill count of a unit: it starts
// from its first snapshot and reports every rise after, however many runs of the watch the snapshots come from.
type Tracker struct {
	last *Snapshot
	// outside is the highest count of each top-level cgroup's kills outside the cage seen so far, so a kill counts once
	// while the cage reads ahead of its parent.
	outside map[string]uint64
}

// Update takes the next snapshot and hands back the kills since the last one, none for the first.
func (t *Tracker) Update(s Snapshot) []Kill {
	// Start from the first snapshot
	if t.last == nil {
		t.outside = map[string]uint64{}
		// Take each top-level cgroup's kills outside the cage as seen
		for name := range s.Tops {
			t.outside[name] = outsideKills(s, name)
		}
		t.last = &s
		return nil
	}
	kills := append(t.cage(s), t.elsewhere(s)...)
	t.last = &s
	return kills
}

// cage hands back the cage's kills since the last snapshot, as many by a limit as the limits behind them allow, the rest
// by the system's shortage.
func (t *Tracker) cage(s Snapshot) []Kill {
	// Leave a snapshot without a cage as it is
	if s.Cage == "" || len(s.Chain) == 0 {
		return nil
	}
	n := less(s.Chain[0].Kills, t.before(s, s.Chain[0].Path).Kills)
	// Leave a cage without new kills as it is
	if n == 0 {
		return nil
	}
	var limits uint64
	// Count the limit events of the cage and of each cgroup above it, the most of them standing for the kills they set off
	for _, l := range s.Chain {
		limits = max(limits, less(l.OOM, t.before(s, l.Path).OOM))
	}
	byLimit := min(n, limits)
	var kills []Kill
	// Report the kills a limit set off
	if byLimit > 0 {
		kills = append(kills, Kill{Cgroup: s.Cage, Cause: CageLimit, Count: byLimit})
	}
	// Report the kills the system's shortage set off
	if n > byLimit {
		kills = append(kills, Kill{Cgroup: s.Cage, Cause: VMPressure, Count: n - byLimit})
	}
	return kills
}

// before is a cgroup's counts in the last snapshot, from the chain or the top-level cgroups, and zero for a cage that
// appeared since, whose every count is new. A cgroup above the cage that the last snapshot lacks counts as unchanged.
func (t *Tracker) before(s Snapshot, path string) Counters {
	// Take the counts from the last chain
	for _, l := range t.last.Chain {
		// Take the cgroup's own counts
		if l.Path == path {
			return l.Counters
		}
	}
	// Take the counts of a top-level cgroup
	if c, ok := t.last.Tops[path]; ok {
		return c
	}
	// Count a new cage from zero
	if path == s.Cage {
		return Counters{}
	}
	// Count a cgroup above the cage as unchanged where the last snapshot lacks it
	for _, l := range s.Chain {
		// Take the cgroup's counts now
		if l.Path == path {
			return l.Counters
		}
	}
	return Counters{}
}

// elsewhere hands back each top-level cgroup's kills outside the cage since the last snapshot. A cgroup that held the
// cage before or holds it now starts afresh where the cage changed, so neither cage's kills count as outside ones.
func (t *Tracker) elsewhere(s Snapshot) []Kill {
	var kills []Kill
	moved := map[string]bool{}
	// Name the top-level cgroups of both cages where the cage changed
	if s.Cage != t.last.Cage {
		moved[topOf(s.Cage)], moved[topOf(t.last.Cage)] = true, true
	}
	// Report each top-level cgroup's kills past the highest count seen
	for _, name := range slices.Sorted(maps.Keys(s.Tops)) {
		outside := outsideKills(s, name)
		// Start afresh where the cage changed in this cgroup
		if moved[name] {
			t.outside[name] = outside
			continue
		}
		// Report the kills past the highest count seen, a new cgroup's from zero
		if outside > t.outside[name] {
			kills = append(kills, Kill{Cgroup: name, Cause: Elsewhere, Count: outside - t.outside[name]})
			t.outside[name] = outside
		}
	}
	// Forget each top-level cgroup that is gone
	for name := range t.outside {
		// Forget the cgroup the snapshot lacks
		if _, ok := s.Tops[name]; !ok {
			delete(t.outside, name)
		}
	}
	return kills
}

// outsideKills is a top-level cgroup's kills beyond the cage's, where the cage lives in it.
func outsideKills(s Snapshot, name string) uint64 {
	// Count the cage's kills apart in its own top-level cgroup
	if s.Cage != "" && len(s.Chain) > 0 && topOf(s.Cage) == name {
		return less(s.Tops[name].Kills, s.Chain[0].Kills)
	}
	return s.Tops[name].Kills
}

// less is a count beyond another, zero where the other reads ahead, which a later read sets right.
func less(a, b uint64) uint64 {
	// Count none where the other reads ahead
	if b > a {
		return 0
	}
	return a - b
}

// topOf is the top-level cgroup a cgroup lives in.
func topOf(path string) string {
	name, _, _ := strings.Cut(path, "/")
	return name
}

// Beat is how often a watch's stream writes an empty line while it waits, so a watch whose reader has gone ends at its
// next beat, and a reader that hears nothing for a few beats knows the stream stalled.
const Beat = 10 * time.Second

// Waits between runs of the watch, growing from the first to the last while each run ends early without a snapshot.
const (
	firstWait = 100 * time.Millisecond
	lastWait  = 5 * time.Second
)

// maxLine is the longest line of the watch's stream the host reads.
const maxLine = 1 << 20

// Follow runs the watch inside the VM through run, turns the snapshots its stream carries into kills for the report,
// and runs it again whenever it ends or stays silent for the given while, until the context ends. One tracker spans
// every run, so the first snapshot of a run reports the kills since the last one of the run before. The run writes the
// watch's stream to the writer it takes and returns once the stream ends.
func Follow(ctx context.Context, run func(ctx context.Context, out io.Writer) error, report func(Kill), silence time.Duration) {
	var t Tracker
	var wait time.Duration
	// Keep the watch running until the caller stops
	for ctx.Err() == nil {
		start := time.Now()
		// Start the waits afresh after a run that carried a snapshot or lasted, and wait longer after one that ended early
		if follow(ctx, run, &t, report, silence) || time.Since(start) > lastWait {
			wait = 0
		} else {
			wait = min(max(2*wait, firstWait), lastWait)
		}
		timer := time.NewTimer(wait)
		// Wait before the next run, or stop once the caller stops
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

// follow runs the watch once, ending it once it stays silent for the while, hands the kills of each snapshot to the
// report, and reports whether the stream carried any snapshot.
func follow(ctx context.Context, run func(ctx context.Context, out io.Writer) error, t *Tracker, report func(Kill), silence time.Duration) bool {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	quiet := time.AfterFunc(silence, cancel)
	defer quiet.Stop()
	r, w := io.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = w.CloseWithError(run(ctx, w))
	}()
	took := false
	s := bufio.NewScanner(r)
	s.Buffer(nil, maxLine)
	// Read each line of the stream until it ends
	for s.Scan() {
		quiet.Reset(silence)
		var snap Snapshot
		// Pass over a beat and a line that fails to read as a snapshot
		if json.Unmarshal(s.Bytes(), &snap) != nil {
			continue
		}
		took = true
		// Hand each kill since the last snapshot to the report
		for _, k := range t.Update(snap) {
			report(k)
		}
	}
	cancel()
	_ = r.Close()
	<-done
	return took
}

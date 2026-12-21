package oom

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Root is where the kernel mounts the cgroup hierarchy.
const Root = "/sys/fs/cgroup"

// eventsFile is the file in each cgroup below the root that counts its memory events, the kernel's notice of each change
// arriving as a modify event on it and on the file of every cgroup above it.
const eventsFile = "memory.events"

// Watcher reads the memory events of the cgroups right below the root, which together hold every process the killer
// may end and hear of every kill below them, and of the cage with the cgroups above it.
type Watcher struct {
	// Root is the cgroup root, the system's where empty.
	Root string
	// System reports the kills anywhere in the system, as the owner of a VM does. The watch reports the cage's kills
	// alone otherwise, as a container engine watches its one container.
	System bool
	// Cage names the cage's cgroup relative to the root, or empty while no cage runs, and the watch knows no cage where
	// it is nil.
	Cage func(ctx context.Context) (string, error)
	// Started hears once the watch has read every count it starts from, where the watcher names it.
	Started func()
}

// watch is the state of one run of a watcher.
type watch struct {
	w    Watcher
	root string
	fd   int
	// tops holds the kill count of each top-level cgroup at the last read, which tells the watch a kill arrived.
	tops map[string]uint64
	// cage is the cage's cgroup, empty while no cage runs.
	cage string
	// sent is the last snapshot the watch handed on.
	sent *Snapshot
}

// Watch reports each out-of-memory kill until the context ends, from the counts at its start on.
func (w Watcher) Watch(ctx context.Context, report func(Kill)) error {
	var t Tracker
	return w.Snapshots(ctx, func(s Snapshot) {
		// Report each kill since the last snapshot
		for _, k := range t.Update(s) {
			report(k)
		}
	})
}

// Snapshots hands on a snapshot of the counts at the start and at every change of a kill count, until the context
// ends.
func (w Watcher) Snapshots(ctx context.Context, send func(Snapshot)) error {
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	// Hand back a system that refuses a watch
	if err != nil {
		return fmt.Errorf("inotify: %w", err)
	}
	f := os.NewFile(uintptr(fd), "inotify")
	defer f.Close()
	s := &watch{w: w, root: cmp.Or(w.Root, Root), fd: fd, tops: map[string]uint64{}}
	rootWD, err := unix.InotifyAddWatch(fd, s.root, unix.IN_CREATE|unix.IN_MOVED_TO|unix.IN_ONLYDIR)
	// Hand back a root that fails to take a watch
	if err != nil {
		return fmt.Errorf("watch %s: %w", s.root, err)
	}
	entries, err := os.ReadDir(s.root)
	// Hand back a root that fails to list
	if err != nil {
		return err
	}
	// Watch every cgroup below the root
	for _, e := range entries {
		// Watch the cgroups alone among the root's files
		if e.IsDir() {
			s.add(e.Name())
		}
	}
	s.resolve(ctx)
	s.scan(ctx, send)
	// Tell the caller the watch runs, where it asks
	if w.Started != nil {
		w.Started()
	}
	stop := context.AfterFunc(ctx, func() { _ = f.Close() })
	defer stop()
	buf := make([]byte, 64*(unix.SizeofInotifyEvent+unix.NAME_MAX+1))
	// Read the kernel's notices until the watch stops
	for {
		n, err := f.Read(buf)
		// End once the caller stops, and hand back a notice that fails to read
		if err != nil {
			// End cleanly where the caller stopped the watch
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		s.created(buf[:n], rootWD)
		s.scan(ctx, send)
	}
}

// Stream writes a snapshot of the counts to the writer as one JSON line at the start and at every change of a kill
// count, with an empty line at every beat in between, so a watch whose reader has gone ends at its next beat. It hands
// back the watch's end, or the failure of a write that finds the reader gone.
func (w Watcher) Stream(ctx context.Context, out io.Writer, beat time.Duration) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var mu sync.Mutex
	enc := json.NewEncoder(out)
	write := func(s *Snapshot) {
		mu.Lock()
		defer mu.Unlock()
		var err error
		// Write a snapshot as its line, and a beat as an empty one
		if s != nil {
			err = enc.Encode(s)
		} else {
			_, err = io.WriteString(out, "\n")
		}
		// End the watch once the reader has gone
		if err != nil {
			cancel(err)
		}
	}
	started := w.Started
	w.Started = func() {
		go beating(ctx, beat, func() { write(nil) })
		// Tell the caller the watch runs, where it asks
		if started != nil {
			started()
		}
	}
	err := w.Snapshots(ctx, func(s Snapshot) { write(&s) })
	// Hand back the failed write that ended the watch
	if cause := context.Cause(ctx); cause != nil && !errors.Is(cause, context.Canceled) {
		return cause
	}
	return err
}

// beating calls the beat at every interval until the context ends.
func beating(ctx context.Context, interval time.Duration, beat func()) {
	t := time.NewTicker(interval)
	defer t.Stop()
	// Beat until the context ends
	for {
		// Stop where the context ends, and beat at each tick
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			beat()
		}
	}
}

// created watches every cgroup the notices name as new below the root, made there or renamed to its name.
func (s *watch) created(buf []byte, rootWD int) {
	// Walk the notices one by one
	for len(buf) >= unix.SizeofInotifyEvent {
		e := (*unix.InotifyEvent)(unsafe.Pointer(&buf[0]))
		end := unix.SizeofInotifyEvent + int(e.Len)
		// Stop at a notice cut short
		if end > len(buf) {
			return
		}
		name := string(bytes.TrimRight(buf[unix.SizeofInotifyEvent:end], "\x00"))
		// Watch a cgroup made or renamed below the root
		if int(e.Wd) == rootWD && e.Mask&(unix.IN_CREATE|unix.IN_MOVED_TO) != 0 && e.Mask&unix.IN_ISDIR != 0 {
			s.add(name)
		}
		buf = buf[end:]
	}
}

// add watches a cgroup below the root from its kill count now, and passes over one whose memory events stay out of
// reach.
func (s *watch) add(name string) {
	// Keep the watch a cgroup has
	if _, ok := s.tops[name]; ok {
		return
	}
	file := filepath.Join(s.root, name, eventsFile)
	// Pass over a cgroup without memory events
	if _, err := unix.InotifyAddWatch(s.fd, file, unix.IN_MODIFY); err != nil {
		return
	}
	c, _ := read(file)
	s.tops[name] = c.Kills
}

// scan reads the counts after a notice, and hands on a snapshot where a kill count or the cage changed.
func (s *watch) scan(ctx context.Context, send func(Snapshot)) {
	snap := s.read(ctx)
	// Hand on a snapshot whose kills differ from the last one's
	if s.sent == nil || changed(*s.sent, snap) {
		s.sent = &snap
		send(snap)
	}
}

// read takes a snapshot: the top-level cgroups first, then the cage, found again where a kill arrived since it may be a
// new cage's, then each cgroup above the cage. So the cage reads at least as high as its share of its parents, and every
// limit behind a kill the cage shows is in the chain. A cgroup that is gone leaves the snapshot, and so does a cage that
// is gone.
func (s *watch) read(ctx context.Context) Snapshot {
	var snap Snapshot
	tops := map[string]Counters{}
	rose := false
	// Read each top-level cgroup's counts
	for name, before := range s.tops {
		c, err := read(filepath.Join(s.root, name, eventsFile))
		// Forget a cgroup that is gone, whose watch the kernel drops with it
		if err != nil {
			delete(s.tops, name)
			continue
		}
		rose = rose || c.Kills > before
		s.tops[name] = c.Kills
		tops[name] = c
	}
	// Show the top-level cgroups where the watch reports kills anywhere in the system
	if s.w.System {
		snap.Tops = tops
	}
	// Find the cage again where a kill arrived
	if rose {
		s.resolve(ctx)
	}
	var chain []Level
	// Read the cage and each cgroup above it, up to its top-level cgroup
	for p := s.cage; p != "" && p != "."; p = path.Dir(p) {
		c, err := read(filepath.Join(s.root, p, eventsFile))
		// Leave a cage that is gone out of the snapshot
		if err != nil {
			return snap
		}
		chain = append(chain, Level{Path: p, Counters: c})
	}
	snap.Cage, snap.Chain = s.cage, chain
	return snap
}

// changed reports whether a kill count or the cage differs between two snapshots.
func changed(a, b Snapshot) bool {
	// Compare the cages and the lengths first
	if a.Cage != b.Cage || len(a.Tops) != len(b.Tops) || len(a.Chain) != len(b.Chain) {
		return true
	}
	// Compare each top-level cgroup's kills
	for name, c := range b.Tops {
		// Name a cgroup whose kills differ
		if a.Tops[name].Kills != c.Kills {
			return true
		}
	}
	// Compare the kills of the cage's chain
	for i, l := range b.Chain {
		// Name a cgroup whose kills differ
		if a.Chain[i].Kills != l.Kills {
			return true
		}
	}
	return false
}

// resolve asks for the cage's cgroup, and keeps the one the watch has where it stays unknown.
func (s *watch) resolve(ctx context.Context) {
	// Know no cage where the watcher names none
	if s.w.Cage == nil {
		return
	}
	p, err := s.w.Cage(ctx)
	// Keep the cage the watch has where the cage stays unknown
	if err != nil {
		return
	}
	s.cage = strings.Trim(p, "/")
}

// read reads a memory.events file's counters.
func read(path string) (Counters, error) {
	b, err := os.ReadFile(path)
	// Hand back a file that is gone or fails to read
	if err != nil {
		return Counters{}, err
	}
	return ParseEvents(b)
}

// CgroupOf names the cgroup a process lives in, relative to the cgroup root, from the process's entry in the unified
// hierarchy.
func CgroupOf(pid int) (string, error) {
	b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "cgroup"))
	// Hand back a process that is gone
	if errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("process %d is gone: %w", pid, err)
	}
	// Hand back an entry that fails to read
	if err != nil {
		return "", err
	}
	return ParseCgroup(b)
}

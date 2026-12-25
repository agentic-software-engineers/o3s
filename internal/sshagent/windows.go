package sshagent

import (
	"cmp"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/approval"
)

// Open is a window that lets a key sign toward its destination or in its namespace until its end.
type Open struct {
	approval.Window
	// Until is when the window closes.
	Until time.Time `json:"until"`
}

// Windows holds the windows open on the host, each until its end, in memory alone, so a restart of the host process
// closes them all.
type Windows struct {
	now  func() time.Time
	mu   sync.Mutex
	open map[approval.Window]time.Time
}

// NewWindows makes an empty set of windows that tells the time by now, or by the clock where now is empty.
func NewWindows(now func() time.Time) *Windows {
	// Tell the time by the clock where the caller names no other
	if now == nil {
		now = time.Now
	}
	return &Windows{now: now, open: map[approval.Window]time.Time{}}
}

// Open opens the window until the end given, keeping a later end the window holds already.
func (w *Windows) Open(win approval.Window, until time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	// Keep the later of the two ends
	if until.After(w.open[win]) {
		w.open[win] = until
	}
}

// Close closes every window of the key with the fingerprint.
func (w *Windows) Close(fingerprint string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	maps.DeleteFunc(w.open, func(win approval.Window, _ time.Time) bool { return win.Key == fingerprint })
}

// Holds reports whether the window is open now.
func (w *Windows) Holds(win approval.Window) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.now().Before(w.open[win])
}

// List hands back every window open now, by key and then by destination and namespace, and forgets the closed ones.
func (w *Windows) List() []Open {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.now()
	maps.DeleteFunc(w.open, func(_ approval.Window, until time.Time) bool { return !now.Before(until) })
	out := make([]Open, 0, len(w.open))
	// Take every window still open
	for win, until := range w.open {
		out = append(out, Open{Window: win, Until: until})
	}
	slices.SortFunc(out, func(a, b Open) int {
		return cmp.Or(cmp.Compare(a.Key, b.Key), cmp.Compare(a.Destination, b.Destination), cmp.Compare(a.Namespace, b.Namespace))
	})
	return out
}

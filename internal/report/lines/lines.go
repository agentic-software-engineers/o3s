// Package lines draws a command's steps on its terminal, each on a line of its own once it settles, and the running
// step beside a spinner on a live terminal.
package lines

import (
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"charm.land/bubbles/v2/spinner"

	"github.com/agentic-software-engineers/o3s/internal/report"
	"github.com/agentic-software-engineers/o3s/internal/status"
)

// symbols mark a settled step's line by how it settled.
var symbols = map[status.Word]string{status.Done: "✓", status.Waiting: "!", status.Failed: "✗"}

// lines draws a command's steps on its terminal: every step on a line of its own once it settles, which stays as it
// is, and at a live terminal the running step on the line below, which the spinner turns on until it settles.
type lines struct {
	mu sync.Mutex
	// out takes the line that names how the command ended, and w the steps.
	out   io.Writer
	w     io.Writer
	live  bool
	board report.Board
	// shown marks the running step's line drawn on the screen, and frame the spinner's frame on it.
	shown bool
	frame int
	// held marks the running step's line kept off the screen while the user answers a prompt.
	held bool
	// partial marks a line written above the running step that has yet to end, which the running step's line waits for.
	partial bool
	stop    chan struct{}
	once    sync.Once
	ended   sync.WaitGroup
}

// New makes a reporter that draws the steps on w, with the running step turning beside the spinner where w is a live
// terminal, and the line that names how the command changed something or found it current on out. A failure's line is
// the caller's to draw, beside the help it points at.
func New(out, w io.Writer, live bool) *report.Reporter {
	l := &lines{out: out, w: w, live: live, stop: make(chan struct{})}
	// Turn the spinner on a live terminal until the command ends
	if live {
		l.ended.Add(1)
		go l.turn()
	}
	return report.NewDrawn(l.take, l.close, l.above, l.hold)
}

// take draws the board once it took an event: the line of a step that settled, and the running step's line anew.
func (l *lines) take(e report.Event) {
	l.mu.Lock()
	defer l.mu.Unlock()
	before := l.board
	l.board = l.board.Apply(e)
	// Name how the command ended on a line of its own, a failure left to the caller
	if e.Kind == report.OutcomeEvent {
		l.clear()
		// Write the summary of a command that changed something or found it current
		if e.Result != report.Failed && e.Text != "" {
			l.endLine()
			fmt.Fprintln(l.out, e.Text)
		}
		return
	}
	// Draw the line of every step this event settled
	was := before.Rows()
	for i, r := range l.board.Rows() {
		// Draw a step that settled just now
		if r.Settled() && (i >= len(was) || !was[i].Settled()) {
			l.clear()
			l.endLine()
			fmt.Fprintln(l.w, settledLine(r))
		}
	}
	l.draw()
}

// endLine ends a line above that ran on, so the next line starts on a line of its own.
func (l *lines) endLine() {
	// End the line that ran on
	if l.partial {
		fmt.Fprintln(l.w)
		l.partial = false
	}
}

// settledLine is the line a settled step keeps: its symbol and title, with why it waits or failed and the command
// that takes a waiting step on.
func settledLine(r report.Row) string {
	line := symbols[r.State] + " " + r.Title
	// Say why the step waits or failed
	if r.Why != "" {
		line += ": " + r.Why
	}
	// Name the command line that takes the waiting step on
	if r.Next != "" {
		line += ", run " + r.Next
	}
	return line
}

// draw draws the running step's line on a live terminal: the spinner's frame, its title, how far it went and its note.
func (l *lines) draw() {
	// Leave the running step undrawn where the terminal is no live one, a prompt holds it or a line above it runs on
	if !l.live || l.held || l.partial {
		return
	}
	l.clear()
	r, ok := l.running()
	// Leave the line empty where no step runs
	if !ok {
		return
	}
	parts := []string{spinner.Dot.Frames[l.frame%len(spinner.Dot.Frames)] + r.Title}
	// Say how far a step with a size went
	if a := r.Amount(); a != "" {
		parts = append(parts, a)
	}
	// Say what the step takes
	if r.Note != "" {
		parts = append(parts, r.Note)
	}
	fmt.Fprint(l.w, strings.Join(parts, "  "))
	l.shown = true
}

// running is the step that runs, and whether one does.
func (l *lines) running() (report.Row, bool) {
	// Find the step that works
	for _, r := range l.board.Rows() {
		// Take the step that works
		if r.State == status.Working {
			return r, true
		}
	}
	return report.Row{}, false
}

// clear takes the running step's line off the screen, where it shows.
func (l *lines) clear() {
	// Clear a line that shows
	if l.shown {
		fmt.Fprint(l.w, "\r\x1b[K")
		l.shown = false
	}
}

// turn moves the spinner on until the command ends.
func (l *lines) turn() {
	defer l.ended.Done()
	t := time.NewTicker(spinner.Dot.FPS)
	defer t.Stop()
	// Draw the next frame at every tick until the command ends
	for {
		select {
		case <-l.stop:
			return
		case <-t.C:
			l.mu.Lock()
			l.frame++
			l.draw()
			l.mu.Unlock()
		}
	}
}

// close stops the spinner and takes the running step's line off the screen, once the command ends.
func (l *lines) close() {
	// Stop the spinner of a live terminal
	if l.live {
		l.once.Do(func() { close(l.stop) })
		l.ended.Wait()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.clear()
}

// above hands back a writer whose lines show above the running step's line, which it draws again below them once a
// line ends.
func (l *lines) above(w io.Writer) io.Writer {
	return writerFunc(func(p []byte) (int, error) {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.clear()
		n, err := w.Write(p)
		// Wait with the running step's line for a line that runs on
		if len(p) > 0 {
			l.partial = p[len(p)-1] != '\n'
		}
		l.draw()
		return n, err
	})
}

// hold runs a function with the running step's line off the screen, and draws it again once the function returns.
func (l *lines) hold(f func() error) error {
	l.mu.Lock()
	l.clear()
	l.held = true
	l.mu.Unlock()
	err := f()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.held = false
	l.draw()
	return err
}

// writerFunc is a function that writes as an io.Writer does.
type writerFunc func(p []byte) (int, error)

// Write hands the bytes to the function.
func (f writerFunc) Write(p []byte) (int, error) {
	return f(p)
}

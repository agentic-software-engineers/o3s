// Package ptytest runs a program in a pseudo-terminal and reads its screen back through a terminal emulator, the way a
// user's terminal shows it, for tests that drive o3s with keys.
package ptytest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"charm.land/cvt"
	"github.com/creack/pty"
)

// Keys are the keys a test names, as a terminal sends them.
var Keys = map[string]string{
	"enter":  "\r",
	"esc":    "\x1b",
	"up":     "\x1b[A",
	"down":   "\x1b[B",
	"right":  "\x1b[C",
	"left":   "\x1b[D",
	"tab":    "\t",
	"space":  " ",
	"ctrl+c": "\x03",
	"ctrl+u": "\x15",
}

// Wait bounds how long a test waits for a screen or for the program to leave, three times as long on CI's slower
// machines.
func Wait() time.Duration {
	// Wait longer on CI
	if os.Getenv("CI") != "" {
		return 15 * time.Second
	}
	return 5 * time.Second
}

// Session is a program running in a pseudo-terminal, read back through a terminal emulator.
type Session struct {
	cmd  *exec.Cmd
	pty  *os.File
	term *cvt.Emulator
	done chan struct{}
	err  error
	// escaped marks an Esc pressed last, which the next key waits behind until a wait for the screen followed it.
	escaped bool
	mu      sync.Mutex
}

// Start runs the command in a pseudo-terminal of the size given, in the folder and with the environment given, with a
// terminal that takes colors.
func Start(dir string, env []string, cols, rows int, name string, args ...string) (*Session, error) {
	cmd := exec.CommandContext(context.Background(), name, args...)
	cmd.Dir = dir
	cmd.Env = append(slices.Clone(env), "TERM=xterm-256color")
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)}) //nolint:gosec // the sizes come from the test
	// Hand back a program that fails to start
	if err != nil {
		return nil, err
	}
	s := &Session{cmd: cmd, pty: f, term: cvt.NewEmulator(cols, rows), done: make(chan struct{})}
	go func() { _, _ = io.Copy(s, f) }()
	go func() { _, _ = io.Copy(f, s.term) }()
	go func() {
		err := cmd.Wait()
		s.mu.Lock()
		s.err = err
		s.mu.Unlock()
		close(s.done)
	}()
	return s, nil
}

// Write hands what the program prints to the terminal emulator, one write at a time, so the screen is read whole.
func (s *Session) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.Write(p)
}

// Screen is the text the terminal emulator shows now.
func (s *Session) Screen() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.String()
}

// Render is the screen the terminal emulator shows now, with its colors and styles as ANSI escape codes.
func (s *Session) Render() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term.Render()
}

// Press presses keys one after another: a key by its name in Keys, any other word typed as it reads. An Esc comes
// last, and the next key waits until a wait for the screen followed it, since the program reads a lone Esc as a key of
// its own only once its escape wait runs out, and an Esc that meets the next key in one read reads as one key with it.
func (s *Session) Press(keys ...string) error {
	// Turn away an Esc that another key follows
	if i := slices.Index(keys, "esc"); i >= 0 && i < len(keys)-1 {
		return fmt.Errorf("keys %q press esc before %q, wait for the screen esc leads to first", keys, keys[i+1])
	}
	// Leave the terminal be where no key is pressed
	if len(keys) == 0 {
		return nil
	}
	s.mu.Lock()
	escaped := s.escaped
	s.mu.Unlock()
	// Turn away keys that would meet the Esc an earlier call pressed last
	if escaped {
		return fmt.Errorf("keys %q follow an esc, wait for the screen esc leads to first", keys)
	}
	// Press every key in turn
	for _, k := range keys {
		seq, named := Keys[k]
		// Type a word outside the named keys as its own text
		if !named {
			seq = k
		}
		// Hand back a terminal that refuses further keys
		if _, err := io.WriteString(s.pty, seq); err != nil {
			return err
		}
	}
	s.mu.Lock()
	s.escaped = keys[len(keys)-1] == "esc"
	s.mu.Unlock()
	return nil
}

// Resize resizes the terminal, the way a user's window does.
func (s *Session) Resize(cols, rows int) error {
	s.mu.Lock()
	s.term.Resize(cols, rows)
	s.mu.Unlock()
	return pty.Setsize(s.pty, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)}) //nolint:gosec // the sizes come from the test
}

// Until checks a condition on the screen again and again until it holds, and reports whether it did within Wait. A
// screen that holds takes keys again after an Esc.
func (s *Session) Until(holds func(screen string) bool) bool {
	return s.follow(Within(func() bool { return holds(s.Screen()) }))
}

// follow takes keys again after an Esc where a wait for the screen held, and hands back whether it held.
func (s *Session) follow(held bool) bool {
	// Take keys again once the screen followed an Esc
	if held {
		s.mu.Lock()
		s.escaped = false
		s.mu.Unlock()
	}
	return held
}

// Left reports whether the program left within Wait, and the error it left with.
func (s *Session) Left() (bool, error) {
	left := Within(func() bool {
		// Report a program that left
		select {
		case <-s.done:
			return true
		default:
			return false
		}
	})
	s.mu.Lock()
	defer s.mu.Unlock()
	return left, s.err
}

// Stop ends a program still running and waits for it to leave.
func (s *Session) Stop() {
	// Kill a program still running
	select {
	case <-s.done:
	default:
		_ = s.cmd.Process.Kill()
		<-s.done
	}
}

// Failed reports whether the error a program left with comes from the program itself, once it ran.
func Failed(err error) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit)
}

// Within checks a condition again and again until it holds, and reports whether it did within Wait.
func Within(holds func() bool) bool {
	end := time.Now().Add(Wait())
	// Check until the condition holds or the wait is over
	for time.Now().Before(end) {
		// Report a condition that holds
		if holds() {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return holds()
}

// Size reads a size written as COLSxROWS.
func Size(text string) (int, int, error) {
	c, r, ok := strings.Cut(text, "x")
	cols, cerr := strconv.Atoi(c)
	rows, rerr := strconv.Atoi(r)
	// Turn away a size that fails to read as at least one column and row
	if !ok || cerr != nil || rerr != nil || cols < 1 || rows < 1 {
		return 0, 0, fmt.Errorf("size %q, want COLSxROWS", text)
	}
	return cols, rows, nil
}

// Lit is the text the screen shows on a background of its own, such as the tab in front, one run of cells per line.
func (s *Session) Lit() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	b := s.term.Bounds()
	// Read every line of the screen
	for y := b.Min.Y; y < b.Max.Y; y++ {
		var run strings.Builder
		// Take every cell on a background of its own
		for x := b.Min.X; x < b.Max.X; x++ {
			c := s.term.CellAt(x, y)
			// Keep a cell on a background
			if c != nil && c.Style.Bg != nil {
				run.WriteString(c.Content)
			}
		}
		// Keep a line that holds such cells
		if t := strings.TrimSpace(run.String()); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// settled is how long the screen stays the same before a test reads it as drawn.
const settled = 150 * time.Millisecond

// Settle waits until the screen stays the same for a moment, and reports whether it did within Wait. A screen that
// settles takes keys again after an Esc.
func (s *Session) Settle() bool {
	last, since := s.Screen(), time.Now()
	return s.follow(Within(func() bool {
		now := s.Screen()
		// Start the moment over where the screen changed
		if now != last {
			last, since = now, time.Now()
			return false
		}
		return time.Since(since) >= settled
	}))
}

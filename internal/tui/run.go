package tui

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/agentic-software-engineers/o3s/internal/report"
)

// lineMsg is one line a running command printed, and whether it redraws the line before it, as a progress bar that
// ends its line in a carriage return does.
type lineMsg struct {
	text   string
	redraw bool
}

// endMsg is the end of a running command, and how it ended.
type endMsg struct {
	err error
	// reason is the error a command on the real terminal left behind.
	reason string
	// told marks a captured command whose output already named its error.
	told bool
}

// stream carries a captured command's lines and then its end to the app, one message at a time.
type stream chan tea.Msg

// next waits for the stream's next message.
func (s stream) next() tea.Cmd {
	return func() tea.Msg { return <-s }
}

// Runner runs the commands a dialog plans, each by its arguments to the binary, so the caller decides how they run,
// as processes or as results it plays back.
type Runner interface {
	// Capture runs a command with the value given on stdin, writes what it prints to out, and hands back how it ended.
	Capture(args []string, stdin string, out io.Writer) error
	// Terminal hands the terminal to a command and calls back with how it ended and the reason it left for failing.
	Terminal(args []string, done func(err error, reason string) tea.Msg) tea.Cmd
}

// capture runs a command through the runner with the value given on stdin, asking it to report its steps as events,
// its output passed into a stream line by line and its end last.
func capture(r Runner, args []string, stdin string) stream {
	s := make(stream, 64)
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	reporting := append(slices.Clone(args), report.EventsFlag)
	go func() {
		err := r.Capture(reporting, stdin, pw)
		_ = pw.Close()
		done <- err
	}()
	go func() {
		lines := bufio.NewScanner(pr)
		lines.Split(splitLines)
		told, redraw := false, false
		// Pass every line on as it comes, a line after a carriage return redrawing the one before, until the command
		// closes its output
		for lines.Scan() {
			text, returned := strings.CutSuffix(lines.Text(), "\r")
			told = told || strings.HasPrefix(strings.TrimSpace(text), "error:")
			s <- lineMsg{text: text, redraw: redraw}
			redraw = returned
		}
		// Name output that fails to read
		if err := lines.Err(); err != nil {
			s <- lineMsg{text: "error: " + err.Error()}
		}
		s <- endMsg{err: <-done, told: told}
	}()
	return s
}

// splitLines splits output into lines at a newline, which it drops, and at a carriage return, which it keeps at the end
// of the line, so the reader knows the next line redraws it.
func splitLines(data []byte, atEOF bool) (int, []byte, error) {
	// Hand back the line before the first newline or carriage return
	if i := bytes.IndexAny(data, "\r\n"); i >= 0 {
		// Keep a carriage return, which marks a line that the next one redraws
		if data[i] == '\r' {
			return i + 1, data[:i+1], nil
		}
		return i + 1, data[:i], nil
	}
	// Hand back the last line of output that lacks a closing newline
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}

// Process runs each command as a process of the binary.
type Process struct {
	// Command builds the command line of a dialog's command, the binary's own.
	Command func(args []string) *exec.Cmd
	// Exec hands the terminal to a command and calls back once the command ends, the program's own way where it is
	// left empty.
	Exec func(cmd *exec.Cmd, fn tea.ExecCallback) tea.Cmd
}

// Capture runs the command's process with the value given on stdin, its output and its errors written to out, in a
// session of its own, so nothing it starts reaches the terminal the menu draws on.
func (p Process) Capture(args []string, stdin string, out io.Writer) error {
	cmd := p.Command(args)
	cmd.Stdin = strings.NewReader(stdin)
	cmd.Stdout, cmd.Stderr = out, out
	cmd.SysProcAttr = detached()
	return cmd.Run()
}

// Terminal runs the command's process on the real terminal and keeps the reason it gives for failing, which it names
// in the events it adds to a file of the menu's.
func (p Process) Terminal(args []string, done func(err error, reason string) tea.Msg) tea.Cmd {
	hand, cmd := p.Exec, p.Command(args)
	// Hand the terminal over the program's own way where the caller leaves it open
	if hand == nil {
		hand = tea.ExecProcess
	}
	file, err := os.CreateTemp("", "o3s-events-*")
	// Run the command as before where the handoff is out of reach
	if err != nil {
		return hand(inTerminal(cmd), func(err error) tea.Msg { return done(err, "") })
	}
	_ = file.Close()
	cmd.Env = append(cmd.Environ(), report.EventsFileEnv+"="+file.Name())
	return hand(inTerminal(cmd), func(err error) tea.Msg {
		data, _ := os.ReadFile(file.Name())
		_ = os.Remove(file.Name())
		reason := ""
		// Take the cause of a failure the command named in its events
		if o, ok := report.ReadOutcome(string(data)); ok && o.Result == report.Failed {
			reason = "error: " + o.Summary
		}
		return done(err, reason)
	})
}

// inTerminal wraps a command that needs the real terminal, so its output stays on screen until the user goes back.
func inTerminal(cmd *exec.Cmd) *exec.Cmd {
	script := `"$@"; status=$?; printf '` + strings.ReplaceAll(backPrompt, "\n", `\n`) + `'; read -r _; exit $status`
	wrapped := exec.Command("sh", append([]string{"-c", script, "sh", cmd.Path}, cmd.Args[1:]...)...) //nolint:gosec,noctx // the menu runs its own binary, which the app's context ends with the program
	wrapped.Env, wrapped.Dir = cmd.Env, cmd.Dir
	return wrapped
}

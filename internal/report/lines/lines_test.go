package lines_test

import (
	"bytes"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"charm.land/cvt"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/report/lines"
)

// Off a live terminal, the lines name every step once as it settles, and nothing while it runs.
func TestLinesNameEachStepOnceItSettles(t *testing.T) {
	var out bytes.Buffer
	r := lines.New(&out, &out, false)
	r.Start(fixture.StepKey, fixture.StepTitle).Done()
	r.Start(fixture.OtherStepKey, fixture.OtherStepTitle).Fail(errors.New(fixture.Refusal))

	_ = r.End(nil)

	want := "✓ " + fixture.StepTitle + "\n✗ " + fixture.OtherStepTitle + ": " + fixture.Refusal + "\n"
	// Require one line per settled step
	if got := out.String(); got != want {
		t.Errorf("lines = %q, want %q", got, want)
	}
}

// At a live terminal, a step that settles while the spinner turns keeps its line whole, and the command's own output
// shows above the running step.
func TestLiveLinesKeepASettledStepWhole(t *testing.T) {
	var out syncBuffer
	r := lines.New(&out, &out, true)
	s := r.Start(fixture.StepKey, fixture.StepTitle)
	time.Sleep(3 * 100 * time.Millisecond)
	_, _ = io.WriteString(r.Above(&out), fixture.Message+"\n")
	s.Done()
	r.Start(fixture.OtherStepKey, fixture.OtherStepTitle)
	time.Sleep(3 * 100 * time.Millisecond)

	_ = r.End(nil)

	screen := card(out.Bytes())
	want := fixture.Message + "\n✓ " + fixture.StepTitle + "\n✓ " + fixture.OtherStepTitle
	// Require the output, then every step on a whole line of its own
	if screen != want {
		t.Errorf("screen =\n%s\nwant\n%s", screen, want)
	}
}

// A line written above the running step in pieces stays whole while the spinner turns between them.
func TestLiveLinesKeepALineWrittenInPiecesWhole(t *testing.T) {
	var out syncBuffer
	r := lines.New(&out, &out, true)
	s := r.Start(fixture.StepKey, fixture.StepTitle)
	above := r.Above(&out)
	_, _ = io.WriteString(above, fixture.Message[:3])
	time.Sleep(3 * 100 * time.Millisecond)
	_, _ = io.WriteString(above, fixture.Message[3:]+"\n")
	s.Done()

	_ = r.End(nil)

	screen := card(out.Bytes())
	want := fixture.Message + "\n✓ " + fixture.StepTitle
	// Require the line whole, then the settled step
	if screen != want {
		t.Errorf("screen =\n%s\nwant\n%s", screen, want)
	}
}

// card is the screen a terminal shows once it took the bytes given, without the padding at the end of each line.
func card(drawn []byte) string {
	e := cvt.NewEmulator(fixture.TerminalColumns, fixture.TerminalRows)
	go func() { _, _ = io.Copy(io.Discard, e) }()
	defer e.Close()
	_, _ = e.Write(bytes.ReplaceAll(drawn, []byte("\n"), []byte("\r\n")))
	rows := strings.Split(e.String(), "\n")
	// Trim the padding of every line
	for i, l := range rows {
		rows[i] = strings.TrimRight(l, " ")
	}
	return strings.TrimRight(strings.Join(rows, "\n"), "\n")
}

// syncBuffer is a buffer the spinner and the test write to and read from in turn.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

// Write appends the bytes.
func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

// Bytes is everything written so far.
func (b *syncBuffer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.buf.Bytes())
}

// Lines write the summary of a command that changed something on its output, apart from the steps.
func TestLinesWriteTheSummaryOnTheOutput(t *testing.T) {
	var out, steps bytes.Buffer
	r := lines.New(&out, &steps, false)
	r.Start(fixture.StepKey, fixture.StepTitle)

	r.Changed(fixture.Message)
	r.Finish()

	// Require the summary on the output and the step on its own
	if out.String() != fixture.Message+"\n" || steps.String() != "✓ "+fixture.StepTitle+"\n" {
		t.Errorf("output = %q, steps = %q", out.String(), steps.String())
	}
}

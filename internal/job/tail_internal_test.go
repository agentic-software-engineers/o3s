package job

import (
	"bytes"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// A flood written in many pieces leaves the tail holding only its last bytes, up to the tail's size.
func TestTailKeepsTheLastBytesOfAFlood(t *testing.T) {
	var flood bytes.Buffer
	var tl tail
	line := fixture.Reply + "\n"

	// Write far more than the tail keeps, one line at a time
	for flood.Len() < 64*tailSize {
		flood.WriteString(line)
		_, _ = tl.Write([]byte(line))
	}

	want := flood.Bytes()[flood.Len()-tailSize:]
	// Require exactly the flood's last bytes, and no more
	if !bytes.Equal(tl.Bytes(), want) {
		t.Errorf("tail holds %d bytes ending %q, want the flood's last %d", len(tl.Bytes()), tl.Bytes()[max(0, len(tl.Bytes())-len(line)):], tailSize)
	}
}

// A single write larger than the tail leaves the tail holding the write's last bytes.
func TestTailKeepsTheEndOfOneLargeWrite(t *testing.T) {
	var tl tail
	large := strings.Repeat(fixture.Host, 2*tailSize/len(fixture.Host)+1) + fixture.Reply

	n, err := tl.Write([]byte(large))

	// Require the whole write taken, and its last bytes kept
	if err != nil || n != len(large) || string(tl.Bytes()) != large[len(large)-tailSize:] {
		t.Errorf("Write = %d, %v, tail ends %q, want %d, nil and the write's last %d bytes", n, err, tl.Bytes()[len(tl.Bytes())-len(fixture.Reply):], len(large), tailSize)
	}
}

// Output shorter than the tail passes through whole.
func TestTailKeepsShortOutputWhole(t *testing.T) {
	var tl tail

	_, _ = tl.Write([]byte(fixture.Host))
	_, _ = tl.Write([]byte(fixture.Reply))

	// Require both writes in order
	if got, want := tl.String(), fixture.Host+fixture.Reply; got != want {
		t.Errorf("tail = %q, want %q", got, want)
	}
}

package screentest

import (
	"bytes"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// A card holds the screen with its styles, each line without its padding and the empty lines below left out.
func TestACardHoldsTheScreenAsShown(t *testing.T) {
	got := Card(20, 4, Frame("\x1b[1mo3s\x1b[m\nab"))

	// Require the styled lines alone
	if want := "\x1b[1mo3s\x1b[m\nab"; got != want {
		t.Errorf("Card() = %q, want %q", got, want)
	}
}

// A card shows a line the renderer redraws by inserting cells, as the renderer does on a page's terminal, which names
// no terminal type and so takes insert mode.
func TestACardShowsCellsTheRendererInserts(t *testing.T) {
	var drawn bytes.Buffer
	r := uv.NewTerminalRenderer(&drawn, nil)
	r.SetFullscreen(true)
	r.SetMapNewline(true)
	r.Resize(20, 1)
	buf := uv.NewScreenBuffer(20, 1)
	// Draw the line, then the line with cells ahead of it
	for _, line := range []string{fixture.Host, "an " + fixture.Host} {
		buf.Clear()
		uv.NewStyledString(line).Draw(buf, buf.Bounds())
		r.Render(buf.RenderBuffer)
		// Stop on a frame the renderer fails to write
		if err := r.Flush(); err != nil {
			t.Fatalf("Setup: %v", err)
		}
	}

	got := Card(20, 1, drawn.Bytes())

	// Require the line the renderer drew last
	if want := "an " + fixture.Host; got != want {
		t.Errorf("Card(%q) = %q, want %q", drawn.String(), got, want)
	}
}

package ptytest_test

import (
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/ptytest"
)

// Render hands back the screen with the colors the program printed it in.
func TestRenderKeepsTheColors(t *testing.T) {
	s, err := ptytest.Start(t.TempDir(), nil, 8, 2, "sh", "-c", `printf '\033[36mword\033[0m'; sleep 30`)
	// Stop where the program fails to start
	if err != nil {
		t.Fatalf("Start() = %v", err)
	}
	t.Cleanup(s.Stop)
	// Stop where the word stays off the screen
	if !s.Until(func(screen string) bool { return strings.Contains(screen, "word") }) {
		t.Fatalf("screen lacks %q after %v:\n%s", "word", ptytest.Wait(), s.Screen())
	}

	got := s.Render()

	want := "\x1b[36mword\x1b[m    " + "\n" + "        "
	// Report a screen whose text or colors differ
	if got != want {
		t.Errorf("Render() = %q, want %q", got, want)
	}
}

// Press turns away an Esc that another key follows, since the program reads the two as one key when they meet.
func TestPressTurnsAwayAnEscThatAnotherKeyFollows(t *testing.T) {
	s, err := ptytest.Start(t.TempDir(), nil, 8, 2, "sh", "-c", "sleep 30")
	// Stop where the program fails to start
	if err != nil {
		t.Fatalf("Start() = %v", err)
	}
	t.Cleanup(s.Stop)

	err = s.Press("esc", "esc")

	// Report an Esc pressed with a key after it
	if err == nil {
		t.Errorf("Press(esc, esc) = nil, want an error")
	}
}

// Press takes an Esc as the last key of a call, after the keys before it.
func TestPressTakesAnEscLast(t *testing.T) {
	s, err := ptytest.Start(t.TempDir(), nil, 8, 2, "sh", "-c", "sleep 30")
	// Stop where the program fails to start
	if err != nil {
		t.Fatalf("Start() = %v", err)
	}
	t.Cleanup(s.Stop)

	err = s.Press("down", "esc")

	// Report a last Esc turned away
	if err != nil {
		t.Errorf("Press(down, esc) = %v, want nil", err)
	}
}

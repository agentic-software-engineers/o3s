package hostd

import (
	"bytes"
	"log"
	"log/slog"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// A line of the standard log reaches the host's logger as a debug line, its message whole and without the newline.
func TestTheStandardLogReachesTheHostLogAsDebug(t *testing.T) {
	var out bytes.Buffer
	l := log.New(debugLines(slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug}))), "", 0)

	l.Println(fixture.Reply)

	// Require one debug line with the message
	if got := out.String(); strings.Count(got, "\n") != 1 || !strings.Contains(got, "level=DEBUG") || !strings.Contains(got, fixture.Reply) {
		t.Errorf("log = %q, want one debug line with %q", got, fixture.Reply)
	}
}

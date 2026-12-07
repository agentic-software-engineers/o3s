package rebuild

import (
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// The log reads the CLI's JSON records as its plain log reads them at the info level, a command's own output included,
// and passes every other line on as it is, written in any pieces.
func TestEventsReadAsThePlainLog(t *testing.T) {
	var log strings.Builder
	e := &events{out: &log}
	out := `{"type":"text","level":3,"timestamp":0,"text":"@devcontainers/cli"}
{"type":"text","level":2,"timestamp":0,"text":"a detail"}
{"type":"start","level":3,"timestamp":1000,"text":"Run: docker compose up -d"}
{"type":"raw","level":3,"timestamp":1001,"text":"\u001b[1m` + fixture.Message + `\u001b[22m\n"}
{"type":"stop","level":3,"timestamp":1002,"text":"Run: docker compose up -d","startTimestamp":1000}
{"type":"progress","name":"Running","status":"failed"}
Error: Command failed: docker compose up -d
    at the stack`

	// Write the output in pieces, as a pipe hands it over
	for i := 0; i < len(out); i += 7 {
		_, _ = e.Write([]byte(out[i:min(i+7, len(out))]))
	}
	e.flush()

	want := `[1970-01-01T00:00:00.000Z] @devcontainers/cli
[1970-01-01T00:00:01.000Z] Start: Run: docker compose up -d
[1970-01-01T00:00:01.001Z] ` + fixture.Message + `
Error: Command failed: docker compose up -d
    at the stack`
	// Require the info records as plain lines, the command's own output stripped of its colors, and the rest as it came
	if log.String() != want {
		t.Errorf("log = %q, want %q", log.String(), want)
	}
}

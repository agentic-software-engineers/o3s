package rebuild

import (
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"strings"
	"time"
)

// infoLevel is the level of the CLI's records its plain log shows by default.
const infoLevel = 3

// escapes matches the terminal's control sequences, which the CLI's plain log strips from what a command printed.
var escapes = regexp.MustCompile(`(\x{9B}|\x1B\[)[0-?]*[ -/]*[@-~]`)

// events reads the log the devcontainer CLI writes as JSON records, which hold what each command it runs printed, and
// writes it as the CLI's plain log reads. Every other line, such as the stack of a failure, passes on as it is.
type events struct {
	out     io.Writer
	pending []byte
}

// event is the part of a record the log reads.
type event struct {
	Type      string `json:"type"`
	Level     int    `json:"level"`
	Timestamp int64  `json:"timestamp"`
	Text      string `json:"text"`
}

// Write takes what the CLI printed, passing on every line it completes.
func (e *events) Write(p []byte) (int, error) {
	e.pending = append(e.pending, p...)
	// Pass on every line the output completes
	for {
		i := bytes.IndexByte(e.pending, '\n')
		// Wait for the rest of a line still being written
		if i < 0 {
			return len(p), nil
		}
		e.line(e.pending[:i+1])
		e.pending = e.pending[i+1:]
	}
}

// flush passes on a last line the output left open.
func (e *events) flush() {
	// Pass on what remains
	if len(e.pending) > 0 {
		e.line(e.pending)
		e.pending = nil
	}
}

// line writes one line as the plain log reads it: a record at the info level or above with its time, the start of a
// step named as such, and a line that reads as no record as it came.
func (e *events) line(l []byte) {
	var ev event
	// Pass on a line that fails to read as a record
	if json.Unmarshal(bytes.TrimSpace(l), &ev) != nil || ev.Type == "" {
		_, _ = e.out.Write(l)
		return
	}
	// Leave out the details below the info level, the end of each step, and the progress the editor shows
	if ev.Level < infoLevel || (ev.Type != "text" && ev.Type != "raw" && ev.Type != "start") {
		return
	}
	text := escapes.ReplaceAllString(ev.Text, "")
	// Name the start of a step
	if ev.Type == "start" {
		text = "Start: " + text
	}
	stamp := time.UnixMilli(ev.Timestamp).UTC().Format("2006-01-02T15:04:05.000Z")
	_, _ = io.WriteString(e.out, "["+stamp+"] "+strings.TrimSuffix(strings.TrimSuffix(text, "\n"), "\r")+"\n")
}

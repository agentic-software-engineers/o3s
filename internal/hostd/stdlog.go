package hostd

import (
	"bytes"
	"context"
	"io"
	"log/slog"
)

// lineLogger hands each line the standard log writes to the host's logger as a debug line.
type lineLogger struct {
	log *slog.Logger
}

// debugLines is a writer for the standard log that turns each of its lines into a debug line of the host's logger, so
// the libraries the host process runs on log where the host logs, with the audit as the record of every decision.
func debugLines(l *slog.Logger) io.Writer {
	return lineLogger{log: l}
}

// Write logs the line as a debug line, without its newline.
func (w lineLogger) Write(p []byte) (int, error) {
	w.log.Log(context.Background(), slog.LevelDebug, string(bytes.TrimRight(p, "\n")))
	return len(p), nil
}

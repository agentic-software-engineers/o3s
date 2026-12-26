package job

import (
	"bytes"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// A value split across writes is masked all the same, and the text around it passes as written.
func TestMaskerMasksAValueSplitAcrossWrites(t *testing.T) {
	var out bytes.Buffer
	m := newMasker(&out, map[string]string{fixture.PlainName: fixture.SecretValue})
	half := len(fixture.SecretValue) / 2

	_, _ = m.Write([]byte("a " + fixture.SecretValue[:half]))
	_, _ = m.Write([]byte(fixture.SecretValue[half:] + " b"))
	_ = m.Flush()

	// Require the value masked by its name
	if got, want := out.String(), "a ["+fixture.PlainName+"] b"; got != want {
		t.Errorf("log %q, want %q", got, want)
	}
}

// The start of a value at the end of the log passes as written once nothing is left to finish it.
func TestMaskerWritesAnUnfinishedStartOnFlush(t *testing.T) {
	var out bytes.Buffer
	m := newMasker(&out, map[string]string{fixture.PlainName: fixture.SecretValue})

	_, _ = m.Write([]byte(fixture.SecretValue[:1]))
	_ = m.Flush()

	// Require the start as written
	if got := out.String(); got != fixture.SecretValue[:1] {
		t.Errorf("log %q, want %q", got, fixture.SecretValue[:1])
	}
}

package supervise_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/supervise"
)

// errRefused is the failure the stand-in manager hands back for a command a test refuses.
var errRefused = errors.New("refused")

// commands stands in for the service manager: it records every command it is asked to run, prints what the test
// gives each, and refuses the ones the test names.
type commands struct {
	ran     [][]string
	printed map[string]string
	refused map[string]bool
}

// run records the command, and refuses it where the test names it, and prints what the test gives it otherwise.
func (c *commands) run(_ context.Context, name string, args ...string) ([]byte, error) {
	cmd := append([]string{name}, args...)
	c.ran = append(c.ran, cmd)
	line := strings.Join(cmd, " ")
	// Refuse a command the test names
	if c.refused[line] {
		return nil, errRefused
	}
	return []byte(c.printed[line]), nil
}

// aService is the service of the test's home.
func aService(t *testing.T) supervise.Service {
	t.Helper()
	return supervise.Service{
		Name:   fixture.HomeName,
		Binary: fixture.Binary,
		Env:    []string{"XDG_STATE_HOME=" + fixture.StateDir},
		Output: filepath.Join(fixture.StateDir, "o3s", "homes", fixture.HomeName, "host.out"),
	}
}

// held reads the file a test expects, and stops the test where it is missing.
func held(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	// Stop when the file stays unread
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

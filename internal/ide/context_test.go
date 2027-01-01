package ide_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/ide"
)

// aDocker fakes Docker's CLI, which logs its arguments and knows a context of the VM's name at the given endpoint where
// there is one.
func aDocker(t *testing.T, endpoint string) string {
	t.Helper()
	log := filepath.Join(t.TempDir(), "docker.log")
	fakes(t, map[string]string{"docker": `echo "$@" >> '` + log + `'
case "$1 $2" in
"context inspect") [ -n '` + endpoint + `' ] && echo '` + endpoint + `' ;;
"context rm") exit 0 ;;
esac`})
	return log
}

// calls reads the arguments every run of the fake Docker took, one run per line.
func calls(t *testing.T, log string) []string {
	t.Helper()
	data, err := os.ReadFile(log)
	// Read a log the fake never wrote as no runs
	if os.IsNotExist(err) {
		return nil
	}
	// Stop when the log stays unread
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

// Removing a VM's Docker context removes the one that reaches the VM, and leaves alone one that reaches elsewhere and
// a machine without Docker's CLI.
func TestRemoveDockerContextTakesOnlyTheVMsOwn(t *testing.T) {
	tests := []struct {
		name, endpoint string
		removed        bool
	}{
		{"the VM's own", "ssh://" + fixture.VMName, true},
		{"one that reaches elsewhere", "ssh://" + fixture.SSHHost, false},
		{"none", "", false},
	}
	// Check every context
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			log := aDocker(t, tt.endpoint)

			err := ide.RemoveDockerContext(t.Context(), fixture.VMName)

			removed := slices.Contains(calls(t, log), "context rm --force "+fixture.VMName)
			// Report a context removed against the case, or a failure
			if err != nil || removed != tt.removed {
				t.Errorf("RemoveDockerContext() = %v, removed %v, want nil, removed %v", err, removed, tt.removed)
			}
		})
	}
}

// A machine without Docker's CLI holds no context to remove.
func TestRemoveDockerContextPassesWithoutDocker(t *testing.T) {
	fakes(t, map[string]string{})

	err := ide.RemoveDockerContext(t.Context(), fixture.VMName)

	// Report a failure where nothing stands to remove
	if err != nil {
		t.Errorf("RemoveDockerContext() = %v, want nil", err)
	}
}

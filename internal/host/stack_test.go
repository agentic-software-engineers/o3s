package host

import (
	"strings"
	"testing"
)

// The stacks on the daemon name the home that holds a name, read from the folder of its first compose file.
func TestStackOwnerNamesTheHome(t *testing.T) {
	aDaemon(t, `echo '[{"Name":"o3s","Status":"running(1)","ConfigFiles":"/homes/a/.devcontainer/compose.yaml,/tmp/devcontainercli/docker-compose.yml"},{"Name":"dev","Status":"exited(1)","ConfigFiles":"/homes/b/.devcontainer/compose.yaml"}]'`)
	tests := map[string]string{"o3s": "/homes/a", "dev": "/homes/b", "free": ""}
	// Ask for every name
	for name, want := range tests {
		got, err := StackOwner(t.Context(), name)

		// Report an owner that differs
		if err != nil || got != want {
			t.Errorf("StackOwner(%q) = %q, %v, want %q", name, got, err, want)
		}
	}
}

// A daemon out of reach is an error that names Docker.
func TestStackOwnerNamesADaemonOutOfReach(t *testing.T) {
	aDaemon(t, "echo 'Cannot connect to the Docker daemon' >&2; exit 1")

	_, err := StackOwner(t.Context(), DefaultStack)

	// Require an error that names Docker
	if err == nil || !strings.Contains(err.Error(), "Docker") {
		t.Errorf("StackOwner() = %v, want an error naming Docker", err)
	}
}

// A stack's name follows the rules compose takes: lowercase letters, digits, dashes and underscores, led by a letter or digit.
func TestValidStack(t *testing.T) {
	tests := map[string]bool{"o3s": true, "dev-2": true, "a_b": true, "": false, "Dev": false, "-dev": false, "dev.1": false}
	// Check every name
	for name, want := range tests {
		// Report a verdict that differs
		if got := ValidStack(name); got != want {
			t.Errorf("ValidStack(%q) = %v, want %v", name, got, want)
		}
	}
}

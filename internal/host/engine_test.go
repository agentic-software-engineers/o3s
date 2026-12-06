package host

import (
	"errors"
	"strings"
	"testing"
)

// anEngine puts a fake docker on PATH that names the engine's and Compose's versions.
func anEngine(t *testing.T, engine, compose string) {
	t.Helper()
	aDaemon(t, `case "$*" in
  version*) echo '`+engine+`' ;;
  "compose version"*) echo '`+compose+`' ;;
esac`)
}

// An engine and a Compose at or past the versions the cage's mounts need pass.
func TestCheckEngineTakesRecentVersions(t *testing.T) {
	tests := []struct{ name, engine, compose string }{
		{"the oldest versions that mount images", "28.0.0", "5.1.0"},
		{"newer versions", "29.9.3", "5.8.1"},
		{"a desktop build of Compose", "29.4.2", "v5.1.3-desktop.1"},
	}
	// Check every engine
	for _, tt := range tests {
		anEngine(t, tt.engine, tt.compose)

		// Report an engine turned away
		if err := CheckEngine(t.Context()); err != nil {
			t.Errorf("%s: CheckEngine() = %v, want nil", tt.name, err)
		}
	}
}

// An engine or a Compose older than the cage's mounts need is turned away, the message naming both versions.
func TestCheckEngineNamesAnOldVersion(t *testing.T) {
	tests := []struct{ name, engine, compose, want string }{
		{"an old engine", "27.5.1", "5.8.1", "Docker Engine 28.0.0 or later, but Docker reports 27.5.1"},
		{"an old Compose", "29.9.3", "2.38.2", "Compose 5.1.0 or later, but Docker reports 2.38.2"},
	}
	// Check every engine
	for _, tt := range tests {
		anEngine(t, tt.engine, tt.compose)

		err := CheckEngine(t.Context())

		// Require the error that names the versions
		if !errors.Is(err, ErrOldEngine) || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: CheckEngine() = %v, want ErrOldEngine naming %q", tt.name, err, tt.want)
		}
	}
}

// A version Docker names in another shape is an error that names Docker.
func TestCheckEngineNamesAnUnreadableVersion(t *testing.T) {
	anEngine(t, "unknown", "5.8.1")

	err := CheckEngine(t.Context())

	// Require an error that names Docker
	if err == nil || errors.Is(err, ErrOldEngine) || !strings.Contains(err.Error(), "Docker") {
		t.Errorf("CheckEngine() = %v, want an error naming Docker", err)
	}
}

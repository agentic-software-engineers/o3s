package host

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// aManager puts a fake systemctl on PATH that runs the script given, standing in for the system's service manager.
func aManager(t *testing.T, script string) {
	t.Helper()
	bin := t.TempDir()
	// Stop when the fake stays unwritten
	if err := os.WriteFile(filepath.Join(bin, "systemctl"), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil { //nolint:gosec // the test runs its fake
		t.Fatalf("Setup: %v", err)
	}
	t.Setenv("PATH", bin)
}

// Sysbox started when the later of its units started, as the system's manager names their starts.
func TestSysboxStartedTakesTheLaterUnit(t *testing.T) {
	aManager(t, `printf 'ActiveEnterTimestamp=@1798711200\n\nActiveEnterTimestamp=@1798714800\n'`)

	got, err := SysboxStarted(t.Context())

	// Require the later start
	if want := time.Unix(1798714800, 0); err != nil || !got.Equal(want) {
		t.Errorf("SysboxStarted() = %v, %v, want %v", got, err, want)
	}
}

// Sysbox whose units have yet to start started at the zero time, so no cage reads as older than it.
func TestSysboxStartedIsZeroBeforeItsUnitsStart(t *testing.T) {
	aManager(t, `printf 'ActiveEnterTimestamp=\n\nActiveEnterTimestamp=\n'`)

	got, err := SysboxStarted(t.Context())

	// Require the zero time
	if err != nil || !got.IsZero() {
		t.Errorf("SysboxStarted() = %v, %v, want the zero time", got, err)
	}
}

// A service manager that fails to answer leaves Sysbox's start unknown.
func TestSysboxStartedNamesAManagerOutOfReach(t *testing.T) {
	aManager(t, "exit 1")

	_, err := SysboxStarted(t.Context())

	// Require the failure named
	if err == nil {
		t.Error("SysboxStarted() = nil, want the manager's failure")
	}
}

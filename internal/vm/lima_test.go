//go:build unix

package vm

import (
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/size"
)

// aLima hands back a manager whose limactl records each start, lists the VMs given, and names their state and size as
// status reads.
func aLima(t *testing.T, vms, status string) (Lima, string) {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	dir := t.TempDir()
	starts := filepath.Join(dir, "starts")
	script := "#!/bin/sh\nshift 2\ncase \"$1 $2\" in\n" +
		"  'list --quiet') printf '%s\\n' '" + vms + "' ;;\n" +
		"  list*) echo '" + status + "' ;;\n" +
		"  start*) echo \"$*\" >> '" + starts + "' ;;\n" +
		"esac\n"
	path := filepath.Join(dir, "limactl")
	// Stop when the fake manager stays unwritten
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil { //nolint:gosec // the fake manager runs as a program
		t.Fatalf("Setup: %v", err)
	}
	return Lima{path: path, engine: "qemu"}, starts
}

// A VM starts with the processors and memory the home sets, Lima's own defaults where it sets none, and a resting VM
// takes the size the home sets where it differs.
func TestStartTakesTheSizeTheHomeSets(t *testing.T) {
	memory, _ := size.ParseMemory(fixture.CageMemory)
	gib := strconv.FormatInt(memory>>30, 10)
	stopped := "Stopped " + strconv.Itoa(fixture.CageCPUs) + " " + strconv.FormatInt(memory, 10)
	tests := []struct {
		name, vms, status string
		set               size.Settings
		want              string
	}{
		{"a new VM at Lima's defaults", "", "", size.Settings{}, "start --name=" + fixture.VMName + " --vm-type=qemu --timeout=30m0s -"},
		{"a new VM at the home's size", "", "", size.Settings{CPUs: fixture.CageCPUs, Memory: memory}, "start --name=" + fixture.VMName + " --vm-type=qemu --timeout=30m0s --cpus=" + strconv.Itoa(fixture.CageCPUs) + " --memory=" + gib + " -"},
		{"a resting VM at Lima's defaults", fixture.VMName, stopped, size.Settings{}, "start " + fixture.VMName},
		{"a resting VM at the home's size", fixture.VMName, stopped, size.Settings{CPUs: fixture.CageCPUs, Memory: memory}, "start " + fixture.VMName},
		{"a resting VM at another size", fixture.VMName, stopped, size.Settings{CPUs: 2 * fixture.CageCPUs, Memory: memory}, "start --cpus=" + strconv.Itoa(2*fixture.CageCPUs) + " " + fixture.VMName},
		{"a running VM", fixture.VMName, "Running 1 1", size.Settings{CPUs: fixture.CageCPUs}, "start " + fixture.VMName},
	}
	// Start every VM
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l, starts := aLima(t, tt.vms, tt.status)

			err := l.Start(t.Context(), fixture.VMName, tt.set, io.Discard)

			got, _ := os.ReadFile(starts)
			// Require the start with the size it takes
			if err != nil || strings.TrimSpace(string(got)) != tt.want {
				t.Errorf("Start() = %v, started with %q, want %q", err, strings.TrimSpace(string(got)), tt.want)
			}
		})
	}
}

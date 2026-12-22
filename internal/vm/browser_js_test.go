package vm

import (
	"errors"
	"io"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// A home kept in the browser leaves every step that needs its VM to the home's own machine.
func TestTheBrowserLeavesEveryVMStepToAMachine(t *testing.T) {
	b := Native{}
	ctx := t.Context()
	// Take every step that needs the VM
	for _, tc := range []struct {
		step string
		run  func() error
	}{
		{"Check", func() error { return Check(b) }},
		{"Create", func() error { return b.Create(ctx, Machine{Name: fixture.VMName}) }},
		{"Start", func() error { return b.Start(ctx, fixture.VMName) }},
		{"Exec", func() error { return b.Exec(ctx, fixture.VMName, nil, io.Discard, io.Discard, "true") }},
		{"Stop", func() error { return b.Stop(ctx, fixture.VMName) }},
		{"Delete", func() error { return b.Delete(ctx, fixture.VMName) }},
	} {
		t.Run(tc.step, func(t *testing.T) {
			// Require the step left to the machine
			if err := tc.run(); !errors.Is(err, ErrOnMachine) {
				t.Errorf("%s() = %v, want %v", tc.step, err, ErrOnMachine)
			}
		})
	}
}

// A home kept in the browser reads its VM as absent.
func TestTheBrowserReadsItsVMAsAbsent(t *testing.T) {
	status, err := Native{}.Status(t.Context(), fixture.VMName)

	// Require the VM read as absent
	if err != nil || status != StatusAbsent {
		t.Errorf("Status() = %q, %v, want %s", status, err, StatusAbsent)
	}
}

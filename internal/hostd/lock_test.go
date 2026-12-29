package hostd_test

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/hostd"
)

// A second hold on a held lock is refused at once, and taken once the first lets go.
func TestTryLockHoldsTheHomeForOneProcess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "host.lock")
	first, err := hostd.TryLock(path)
	// Stop when the first hold fails
	if err != nil {
		t.Fatalf("Setup: TryLock = %v", err)
	}

	_, second := hostd.TryLock(path)
	_ = first.Release()
	third, after := hostd.TryLock(path)

	// Require the refusal while held and the hold once free
	if !errors.Is(second, hostd.ErrHeld) || after != nil {
		t.Errorf("TryLock while held = %v, after release = %v, want ErrHeld then nil", second, after)
	}
	// Let go of the last hold
	if third != nil {
		_ = third.Release()
	}
}

// The holder of a home names its pid in the lock file, and the name goes once it lets go.
func TestTheHolderNamesItsPIDUntilItLetsGo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	lock, err := hostd.TryLock(path)
	// Stop when the hold fails
	if err != nil {
		t.Fatalf("Setup: TryLock = %v", err)
	}

	err = lock.Name(holderPID)
	named := hostd.Holder(path)
	_ = lock.Release()
	left := hostd.Holder(path)

	// Require the pid while the hold lasts, and none after
	if err != nil || named != holderPID || left != 0 {
		t.Errorf("Name = %v, holder %d then %d, want nil, %d then 0", err, named, left, holderPID)
	}
}

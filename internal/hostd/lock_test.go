package hostd_test

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/hostd"
)

// A second hold on a held lock is refused at once, and taken once the first lets go.
func TestTryLockHoldsTheHomeForOneProcess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "host.lock")
	first, err := hostd.TryLock(path, holderPID)
	// Stop when the first hold fails
	if err != nil {
		t.Fatalf("Setup: TryLock = %v", err)
	}

	_, second := hostd.TryLock(path, holderPID)
	_ = first.Release()
	third, after := hostd.TryLock(path, holderPID)

	// Require the refusal while held and the hold once free
	if !errors.Is(second, hostd.ErrHeld) || after != nil {
		t.Errorf("TryLock while held = %v, after release = %v, want ErrHeld then nil", second, after)
	}
	// Let go of the last hold
	if third != nil {
		_ = third.Release()
	}
}

// The holder of a home is named in the lock file from the moment it takes the hold, over the name a holder that
// crashed left behind, and the name goes once it lets go.
func TestTheHolderIsNamedFromTheMomentItTakesTheHold(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	// Stop when the crashed holder's name fails to land
	if err := os.WriteFile(path, []byte("\x00"+strconv.Itoa(crashedPID)), 0o600); err != nil {
		t.Fatalf("Setup: WriteFile = %v", err)
	}

	lock, err := hostd.TryLock(path, holderPID)
	named := hostd.Holder(path)
	// Let go of a hold the lock took
	if err == nil {
		_ = lock.Release()
	}
	left := hostd.Holder(path)

	// Require the new holder named while the hold lasts, and none after
	if err != nil || named != holderPID || left != 0 {
		t.Errorf("TryLock = %v, holder %d then %d, want nil, %d then 0", err, named, left, holderPID)
	}
}

// crashedPID is the pid a holder that crashed left in the lock file.
const crashedPID = 999999

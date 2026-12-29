package hostd_test

import (
	"errors"
	"path/filepath"
	"syscall/js"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/hostd"
)

// anotherTab holds the Web Lock of the path as another tab of the origin would, and hands back how that tab lets go.
func anotherTab(t *testing.T, path string) func() {
	t.Helper()
	held := make(chan js.Value, 1)
	keep := js.FuncOf(func(_ js.Value, args []js.Value) any {
		held <- args[0]
		return nil
	})
	t.Cleanup(keep.Release)
	hold := js.FuncOf(func(js.Value, []js.Value) any {
		return js.Global().Get("Promise").New(keep)
	})
	t.Cleanup(hold.Release)

	js.Global().Get("navigator").Get("locks").Call("request", path, hold)

	release := <-held
	return func() { release.Invoke() }
}

// A home another tab of the origin holds is refused at once.
func TestTryLockRefusesAHomeAnotherTabHolds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "host.lock")
	t.Cleanup(anotherTab(t, path))

	_, err := hostd.TryLock(path, holderPID)

	// Require the refusal while the other tab holds the home
	if !errors.Is(err, hostd.ErrHeld) {
		t.Errorf("TryLock while another tab holds it = %v, want ErrHeld", err)
	}
}

// A home another tab of the origin held is taken once that tab lets go.
func TestTryLockTakesAHomeOnceAnotherTabLetsGo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "host.lock")
	letGo := anotherTab(t, path)
	letGo()

	lock, err := hostd.TryLock(path, holderPID)

	// Require the hold once the other tab lets go
	if err != nil {
		t.Fatalf("TryLock after another tab lets go = %v, want nil", err)
	}
	_ = lock.Release()
}

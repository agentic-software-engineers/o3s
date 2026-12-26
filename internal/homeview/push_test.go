//go:build unix

package homeview_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/homeview"
	"github.com/agentic-software-engineers/o3s/internal/vm/vmtest"
)

// A push streams the home's view through the VM's shell into the command that receives it there.
func TestPushFillsTheVMThroughItsShell(t *testing.T) {
	home, cert := aHostHome(t)
	dst := t.TempDir()

	err := homeview.Push(t.Context(), vmtest.Local{}, fixture.VMName, []string{"tar", "-x", "-C", dst}, home, cert)

	settings, readErr := os.ReadFile(filepath.Join(dst, "o3s", "o3s.json"))
	list, listErr := os.ReadFile(filepath.Join(dst, "o3s", "secrets.filled"))
	// Require the home's settings and its list of filled secrets in the VM
	if err != nil || readErr != nil || listErr != nil || string(settings) != `{"hosts": []}` || string(list) != fixture.Secret+"="+fixture.SecretMarker+"\n" {
		t.Errorf("Push() = %v, settings %q, %v, list %q, %v", err, settings, readErr, list, listErr)
	}
}

// A push the VM turns away names the receiving command's own words.
func TestPushNamesAReceiveThatFails(t *testing.T) {
	home, cert := aHostHome(t)

	err := homeview.Push(t.Context(), vmtest.Local{}, fixture.VMName, []string{"sh", "-c", "cat >/dev/null; echo " + fixture.Message + " >&2; exit 3"}, home, cert)

	// Require the receiving command's words
	if err == nil || !strings.Contains(err.Error(), fixture.Message) {
		t.Errorf("Push() = %v, want an error naming %q", err, fixture.Message)
	}
}

// timing is how long the test's watch waits for changes to settle and before it tries a failed push again.
var timing = homeview.Timing{Settle: 20 * time.Millisecond, Retry: 20 * time.Millisecond, MaxRetry: 40 * time.Millisecond}

// watching watches a home in the background with the push given until the test ends, and hands back the watch.
func watching(t *testing.T, home string, push func(context.Context) error) *homeview.Watch {
	t.Helper()
	w, err := homeview.NewWatch(home)
	// Stop when the watch fails to start
	if err != nil {
		t.Fatalf("Setup: NewWatch() = %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx, timing, push, nil) }()
	t.Cleanup(func() {
		cancel()
		// Report a watch that ends with a failure
		if err := <-done; err != nil {
			t.Errorf("Run() = %v, want a clean end", err)
		}
	})
	return w
}

// pushes watches a home in the background and hands back, for each push it makes, the home's settings as the push
// finds them.
func pushes(t *testing.T, home string) <-chan string {
	t.Helper()
	out := make(chan string, 64)
	watching(t, home, func(context.Context) error {
		data, _ := os.ReadFile(filepath.Join(home, "o3s.json"))
		out <- string(data)
		return nil
	})
	return out
}

// next waits for the next push and hands back what it found, and reports whether one came in time.
func next(pushed <-chan string) (string, bool) {
	// Take the next push, or give up once the wait runs out
	select {
	case got := <-pushed:
		return got, true
	case <-time.After(5 * time.Second):
		return "", false
	}
}

// A watch pushes the view once as it starts, so the VM holds the home's files from the start.
func TestWatchPushesAsItStarts(t *testing.T) {
	home := t.TempDir()
	write(t, home, map[string]file{"o3s.json": {fixture.Message, 0o644}})

	pushed := pushes(t, home)

	// Require a push of the files as they stand
	if got, ok := next(pushed); !ok || got != fixture.Message {
		t.Errorf("first push found %q, %v, want %q", got, ok, fixture.Message)
	}
}

// A push that fails is tried again until it lands, with no change to the files, so a VM that was down when they
// changed gets them once it is up.
func TestWatchTriesAFailedPushAgain(t *testing.T) {
	home := t.TempDir()
	tries := make(chan error, 8)
	failing := 2
	watching(t, home, func(context.Context) error {
		var err error
		// Fail the first pushes, as a VM that is still down does
		if failing > 0 {
			failing--
			err = errors.New(fixture.Message)
		}
		tries <- err
		return err
	})

	var got []error
	// Take the pushes until one lands or the wait runs out
	for len(got) == 0 || got[len(got)-1] != nil {
		// Take the next push, or stop once the wait runs out
		select {
		case err := <-tries:
			got = append(got, err)
		case <-time.After(5 * time.Second):
			t.Fatalf("pushes = %v, want two failures and a push that lands", got)
		}
	}

	// Require two failed pushes before the one that landed
	if len(got) != 3 {
		t.Errorf("pushes = %v, want two failures and a push that lands", got)
	}
}

// A push asked for pushes the view at once and hands back how it went.
func TestWatchPushesWhenAsked(t *testing.T) {
	home := t.TempDir()
	pushed := make(chan struct{}, 8)
	fail := errors.New(fixture.Message)
	failing := false
	w := watching(t, home, func(context.Context) error {
		pushed <- struct{}{}
		// Fail the push the test asks to fail
		if failing {
			return fail
		}
		return nil
	})
	started := false
	// Take the push the watch makes as it starts, or move on once the wait runs out
	select {
	case <-pushed:
		started = true
	case <-time.After(5 * time.Second):
	}

	landed := w.Push(t.Context())
	failing = true
	refused := w.Push(t.Context())

	// Require a push for each ask, each one's outcome handed back
	if !started || landed != nil || !errors.Is(refused, fail) {
		t.Errorf("started %v, asked pushes = %v and %v, want a start, nil and %v", started, landed, refused, fail)
	}
}

// A push asked for once the watch has ended says so at once.
func TestWatchRefusesAPushOnceItEnds(t *testing.T) {
	w, err := homeview.NewWatch(t.TempDir())
	// Stop when the watch fails to start
	if err != nil {
		t.Fatalf("Setup: NewWatch() = %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_ = w.Run(ctx, timing, func(context.Context) error { return nil }, nil)

	err = w.Push(t.Context())

	// Require the end named
	if !errors.Is(err, homeview.ErrWatchEnded) {
		t.Errorf("Push() after the end = %v, want %v", err, homeview.ErrWatchEnded)
	}
}

// A change to the home's files, in a folder that stood or in one that appeared since, pushes the view once the changes
// settle.
func TestWatchPushesOnceTheFilesChange(t *testing.T) {
	home := t.TempDir()
	pushed := pushes(t, home)
	_, started := next(pushed)

	write(t, home, map[string]file{"new/o3s.json": {"{}", 0o644}})
	_, first := next(pushed)
	write(t, home, map[string]file{"new/o3s.json": {`{"hosts": []}`, 0o644}})
	_, second := next(pushed)

	// Require a push for the new folder and one for the change inside it
	if !started || !first || !second {
		t.Errorf("pushes at the start %v, after a new folder %v, after a change inside it %v, want all", started, first, second)
	}
}

// A folder renamed in the home stays under watch by its new name, so a change inside it pushes the view.
func TestWatchFollowsARenamedFolder(t *testing.T) {
	home := t.TempDir()
	write(t, home, map[string]file{"a/o3s.json": {"{}", 0o644}})
	pushed := pushes(t, home)
	_, started := next(pushed)
	// Stop when the folder keeps its name
	if err := os.Rename(filepath.Join(home, "a"), filepath.Join(home, "b")); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	_, renamed := next(pushed)

	write(t, home, map[string]file{"b/o3s.json": {fixture.Message, 0o644}})
	_, changed := next(pushed)

	// Require a push for the rename and one for the change inside the renamed folder
	if !started || !renamed || !changed {
		t.Errorf("pushes at the start %v, after the rename %v, after a change inside it %v, want all", started, renamed, changed)
	}
}

// A burst of changes ends in a push of the burst's last change once the home settles, whatever the pushes the burst
// set off on its way.
func TestWatchEndsABurstWithItsLastChange(t *testing.T) {
	home := t.TempDir()
	pushed := pushes(t, home)
	_, started := next(pushed)
	last := ""

	// Change the home many times in a row
	for i := range 10 {
		last = strings.Repeat("x", i)
		write(t, home, map[string]file{"o3s.json": {last, 0o644}})
	}

	got, ok := next(pushed)
	// Read the pushes until one carries the burst's last change or none comes in time
	for ok && got != last {
		got, ok = next(pushed)
	}
	// Require a push that carries the burst's last change
	if !started || !ok {
		t.Errorf("pushes after the burst ended at %q, %v, want one carrying %q", got, ok, last)
	}
}

// A change to a home's files reaches its VM through the watch and the VM's shell by itself.
func TestAChangeReachesTheVMThroughTheWatch(t *testing.T) {
	home, cert := aHostHome(t)
	dst := t.TempDir()
	done := make(chan error, 64)
	watching(t, home, func(ctx context.Context) error {
		err := homeview.Push(ctx, vmtest.Local{}, fixture.VMName, []string{"tar", "-x", "-C", dst}, home, cert)
		done <- err
		return err
	})
	// Stop when the push as the watch starts fails
	if err := <-done; err != nil {
		t.Fatalf("Setup: first Push() = %v", err)
	}

	write(t, home, map[string]file{"o3s.json": {fixture.Message, 0o644}})

	err := <-done
	got, readErr := os.ReadFile(filepath.Join(dst, "o3s", "o3s.json"))
	// Require the change in the VM
	if err != nil || readErr != nil || string(got) != fixture.Message {
		t.Errorf("Push() = %v, o3s.json in the VM = %q, %v, want %q", err, got, readErr, fixture.Message)
	}
}

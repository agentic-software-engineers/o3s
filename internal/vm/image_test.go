//go:build linux || darwin || windows

package vm

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// The files a test VM's folder holds as its root disk and its data disk.
const (
	testRoot = "root.img"
	testData = "data.img"
)

// aVMFolder makes a VM's folder that boots a root disk holding the message from the image, with a data disk beside it,
// and hands back the folder and its roots.
func aVMFolder(t *testing.T, image string) (string, roots) {
	t.Helper()
	dir := t.TempDir()
	r := rootsIn(dir, testRoot)
	// Stop when the folder fails to fill
	if err := errors.Join(
		writeMachine(dir, Machine{Name: fixture.VMName, Image: Base{Sum: image}}),
		os.WriteFile(r.boot, []byte(fixture.Message), 0o600),
		os.WriteFile(filepath.Join(dir, testData), nil, 0o600),
	); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return dir, r
}

// stageReply stages a root disk holding the reply from the newer image.
func stageReply(t *testing.T, dir string, r roots) {
	t.Helper()
	_, err := stageRoot(dir, r, filepath.Join(dir, testData), Base{Sum: fixture.NewerImageSum}, func(path string, _ int64) error {
		return os.WriteFile(path, []byte(fixture.Reply), 0o600)
	})
	// Stop when the image fails to stage
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
}

// booted reads the root disk a VM boots and the image its machine records.
func booted(t *testing.T, dir string, r roots) (string, string) {
	t.Helper()
	disk, _ := os.ReadFile(r.boot)
	m, err := readMachine(dir)
	// Stop when the machine fails to read
	if err != nil {
		t.Fatalf("readMachine: %v", err)
	}
	return string(disk), m.Image.Sum
}

// keepMachine keeps a machine in a VM's folder.
func keepMachine(t *testing.T, dir string, m Machine) {
	t.Helper()
	// Stop when the machine fails to keep
	if err := writeMachine(dir, m); err != nil {
		t.Fatalf("Setup: %v", err)
	}
}

// up is a start whose guest comes up.
func up(context.Context) error { return nil }

// errHang is a guest that fails to come up.
var errHang = notUp{error: errors.New("the VM ended before its guest said it was up")}

// errSlow is a guest still silent once the wait for it runs out.
var errSlow = notUp{error: errors.New("the guest is yet to say it is up"), slow: true}

// failing is a start whose guest fails as given while the VM boots the newer image, and comes up on every other disk.
func failing(r roots, err error) func(context.Context) error {
	return func(context.Context) error {
		// Fail the guest of the newer image
		if disk, _ := os.ReadFile(r.boot); string(disk) == fixture.Reply {
			return err
		}
		return nil
	}
}

// A staged image takes the booted disk's place at the next start, and its fallback goes once the guest is up.
func TestAStagedImageBootsAndKeepsNoFallbackOnceUp(t *testing.T) {
	dir, r := aVMFolder(t, fixture.ImageSum)
	stageReply(t, dir, r)

	err := bootRoot(t.Context(), dir, r, up, up)

	// Require the new disk booted, its image recorded and the fallback gone
	disk, image := booted(t, dir, r)
	if err != nil || disk != fixture.Reply || image != fixture.NewerImageSum || exists(r.fallback) || exists(r.staged) {
		t.Errorf("bootRoot() = %v, boots %q of %s, fallback %t, want %q of %s and no fallback", err, disk, image, exists(r.fallback), fixture.Reply, fixture.NewerImageSum)
	}
}

// A stage records when it made the staged disk, and the start that boots the disk leaves no image waiting.
func TestAStageRecordsItsTimeUntilTheStartBootsIt(t *testing.T) {
	dir, r := aVMFolder(t, fixture.ImageSum)
	before := time.Now().UTC().Add(-time.Second)
	stageReply(t, dir, r)
	waiting, err := readMachine(dir)
	// Stop when the machine fails to read
	if err != nil {
		t.Fatalf("readMachine: %v", err)
	}

	bootErr := bootRoot(t.Context(), dir, r, up, up)

	after, err := readMachine(dir)
	// Require the stage's time recorded while the disk waits, and none once the start booted it
	if err != nil || bootErr != nil || waiting.StagedAt.Before(before) || !after.StagedAt.IsZero() {
		t.Errorf("staged at %v, after the start %v, %v, %v, want a time after %v and then none", waiting.StagedAt, after.StagedAt, err, bootErr, before)
	}
}

// An urgent fix belongs to the staged image that brings it, so the start that boots the image, and the stage of a later
// one, leave no fix waiting.
func TestAnUrgentFixGoesWithItsStagedImage(t *testing.T) {
	later := func(dir string, r roots) error {
		_, err := stageRoot(dir, r, filepath.Join(dir, testData), Base{Sum: fixture.LatestImageSum}, func(path string, _ int64) error {
			return os.WriteFile(path, nil, 0o600)
		})
		return err
	}
	// Take the staged image in each way
	for name, take := range map[string]func(dir string, r roots) error{
		"start":       func(dir string, r roots) error { return bootRoot(t.Context(), dir, r, up, up) },
		"later stage": later,
	} {
		t.Run(name, func(t *testing.T) {
			dir, r := aVMFolder(t, fixture.ImageSum)
			stageReply(t, dir, r)
			m, err := readMachine(dir)
			// Stop when the machine fails to read
			if err != nil {
				t.Fatalf("readMachine: %v", err)
			}
			m.Urgent = fixture.Reason
			keepMachine(t, dir, m)

			err = take(dir, r)

			// Require a record free of the fix
			if after, readErr := readMachine(dir); err != nil || readErr != nil || after.Urgent != "" {
				t.Errorf("the record names the fix %q, %v, %v, want none", after.Urgent, err, readErr)
			}
		})
	}
}

// A new image whose guest fails to come up leaves the VM booting its earlier disk, with the failure named.
func TestANewImageThatFailsToComeUpRollsBack(t *testing.T) {
	dir, r := aVMFolder(t, fixture.ImageSum)
	stageReply(t, dir, r)
	starts, stops := 0, 0
	start := func(context.Context) error {
		starts++
		// Fail the first start, the new image's
		if starts == 1 {
			return errHang
		}
		return nil
	}

	err := bootRoot(t.Context(), dir, r, start, func(context.Context) error { stops++; return nil })

	// Require the earlier disk booted again, its image recorded, after one stop
	disk, image := booted(t, dir, r)
	if !errors.Is(err, ErrRolledBack) || !errors.Is(err, errHang) || disk != fixture.Message || image != fixture.ImageSum || starts != 2 || stops != 1 || exists(r.fallback) {
		t.Errorf("bootRoot() = %v after %d starts and %d stops, boots %q of %s, want ErrRolledBack and %q of %s", err, starts, stops, disk, image, fixture.Message, fixture.ImageSum)
	}
}

// A start that fails before its guest can be judged keeps the trial of the new image for the next start, so a failure
// of the host never rolls a new image back.
func TestAStartThatFailsBeforeTheGuestKeepsTheTrial(t *testing.T) {
	dir, r := aVMFolder(t, fixture.ImageSum)
	stageReply(t, dir, r)
	errHost := errors.New("the hypervisor is out of reach")
	stops := 0

	err := bootRoot(t.Context(), dir, r, func(context.Context) error { return errHost }, func(context.Context) error {
		stops++
		return nil
	})

	// Require the host's failure, with the new disk booted and the fallback kept for the next start
	disk, _ := booted(t, dir, r)
	if !errors.Is(err, errHost) || errors.Is(err, ErrRolledBack) || stops != 0 || disk != fixture.Reply || !exists(r.fallback) {
		t.Errorf("bootRoot() = %v, %d stops, boots %q, fallback %t, want the host's failure with the trial kept", err, stops, disk, exists(r.fallback))
	}
}

// A start without a staged image boots the disk the VM has.
func TestAStartWithoutAStagedImageBootsTheSameDisk(t *testing.T) {
	dir, r := aVMFolder(t, fixture.ImageSum)

	err := bootRoot(t.Context(), dir, r, up, up)

	// Require the same disk and image
	disk, image := booted(t, dir, r)
	if err != nil || disk != fixture.Message || image != fixture.ImageSum {
		t.Errorf("bootRoot() = %v, boots %q of %s, want %q of %s", err, disk, image, fixture.Message, fixture.ImageSum)
	}
}

// Staging the image a VM boots already leaves nothing waiting.
func TestStagingTheBootedImageStagesNothing(t *testing.T) {
	dir, r := aVMFolder(t, fixture.ImageSum)

	staged, err := stageRoot(dir, r, filepath.Join(dir, testData), Base{Sum: fixture.ImageSum}, func(string, int64) error {
		t.Fatal("the stage made a disk")
		return nil
	})

	// Require no image waiting
	if err != nil || staged || exists(r.staged) {
		t.Errorf("stageRoot() = %t, %v, want false and no staged disk", staged, err)
	}
}

// A VM that keeps the home's data on its root disk keeps its image.
func TestAVMWithoutADataDiskKeepsItsImage(t *testing.T) {
	dir, r := aVMFolder(t, fixture.ImageSum)
	_ = os.Remove(filepath.Join(dir, testData))

	staged, err := stageRoot(dir, r, filepath.Join(dir, testData), Base{Sum: fixture.NewerImageSum}, func(path string, _ int64) error {
		return os.WriteFile(path, []byte(fixture.Reply), 0o600)
	})

	// Require the stage turned away
	if !errors.Is(err, ErrNoDataDisk) || staged || exists(r.staged) {
		t.Errorf("stageRoot() = %t, %v, want ErrNoDataDisk and no staged disk", staged, err)
	}
}

// A start the caller ends keeps the new image's trial for the next start.
func TestAStartTheCallerEndsKeepsTheTrial(t *testing.T) {
	dir, r := aVMFolder(t, fixture.ImageSum)
	stageReply(t, dir, r)
	ctx, cancel := context.WithCancel(t.Context())

	err := bootRoot(ctx, dir, r, func(context.Context) error { cancel(); return context.Canceled }, up)

	// Require the new disk in place and the fallback kept
	disk, image := booted(t, dir, r)
	if !errors.Is(err, context.Canceled) || disk != fixture.Reply || image != fixture.NewerImageSum || !exists(r.fallback) {
		t.Errorf("bootRoot() = %v, boots %q of %s, fallback %t, want the trial kept", err, disk, image, exists(r.fallback))
	}
}

// Every step a start cut off, from the stage to the revert, finishes at the next start, which boots a whole state.
func TestEveryCutOffStepFinishesAtTheNextStart(t *testing.T) {
	cases := []struct {
		name        string
		cut         func(t *testing.T, dir string, r roots)
		disk, image string
		rejected    string
	}{
		{
			name: "a swap cut off once the fallback appeared",
			cut: func(t *testing.T, dir string, r roots) {
				t.Helper()
				stageReply(t, dir, r)
				_ = os.Link(r.boot, r.fallback)
			},
			disk: fixture.Reply, image: fixture.NewerImageSum,
		},
		{
			name: "a swap cut off once the staged disk moved",
			cut: func(t *testing.T, dir string, r roots) {
				t.Helper()
				stageReply(t, dir, r)
				_ = os.Link(r.boot, r.fallback)
				_ = os.Rename(r.staged, r.boot)
			},
			disk: fixture.Reply, image: fixture.NewerImageSum,
		},
		{
			name: "a keep cut off once recorded",
			cut: func(t *testing.T, dir string, r roots) {
				t.Helper()
				_ = os.Link(r.boot, r.fallback)
				_ = os.Remove(r.boot)
				_ = os.WriteFile(r.boot, []byte(fixture.Reply), 0o600)
				keepMachine(t, dir, Machine{Name: fixture.VMName, Image: Base{Sum: fixture.NewerImageSum}})
			},
			disk: fixture.Reply, image: fixture.NewerImageSum,
		},
		{
			name: "a revert cut off once the fallback moved back",
			cut: func(t *testing.T, dir string, _ roots) {
				t.Helper()
				keepMachine(t, dir, Machine{Name: fixture.VMName, Image: Base{Sum: fixture.NewerImageSum}, Fallback: Base{Sum: fixture.ImageSum}})
			},
			disk: fixture.Message, image: fixture.ImageSum, rejected: fixture.NewerImageSum,
		},
		{
			name: "a stage cut off before it recorded the disk's image",
			cut: func(_ *testing.T, _ string, r roots) {
				_ = os.WriteFile(r.staged, []byte(fixture.Reply), 0o600)
			},
			disk: fixture.Message, image: fixture.ImageSum,
		},
	}
	// Cut off each step and start the VM again
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir, r := aVMFolder(t, fixture.ImageSum)
			c.cut(t, dir, r)

			err := bootRoot(t.Context(), dir, r, up, up)

			// Require the state the step leads to, with no disk left beside the booted one
			disk, image := booted(t, dir, r)
			m, _ := readMachine(dir)
			if err != nil || disk != c.disk || image != c.image || m.Rejected.Sum != c.rejected || exists(r.fallback) || exists(r.staged) {
				t.Errorf("bootRoot() = %v, boots %q of %s, rejects %q, fallback %t, staged %t, want %q of %s rejecting %q", err, disk, image, m.Rejected.Sum, exists(r.fallback), exists(r.staged), c.disk, c.image, c.rejected)
			}
		})
	}
}

// A new image that is slow to come up leaves the VM on its earlier disk and waits for another start, and its last try
// has the VM take it no more.
func TestASlowImageGetsItsTries(t *testing.T) {
	dir, r := aVMFolder(t, fixture.ImageSum)
	stageReply(t, dir, r)
	// Start the VM once for each try
	for try := 1; try <= mostTries; try++ {
		err := bootRoot(t.Context(), dir, r, failing(r, errSlow), up)

		disk, image := booted(t, dir, r)
		m, _ := readMachine(dir)
		// Require the earlier disk booted again after every try
		if !errors.Is(err, ErrRolledBack) || !errors.Is(err, errSlow) || disk != fixture.Message || image != fixture.ImageSum || exists(r.fallback) {
			t.Fatalf("try %d: bootRoot() = %v, boots %q of %s, fallback %t, want ErrRolledBack and %q of %s", try, err, disk, image, exists(r.fallback), fixture.Message, fixture.ImageSum)
		}
		// Require the failure to name what becomes of the image
		if last := try == mostTries; strings.Contains(err.Error(), "takes the new image no more") != last || strings.Contains(err.Error(), "tries the new image again") == last {
			t.Errorf("try %d: bootRoot() = %v, want another try named up to try %d and none from then on", try, err, mostTries)
		}
		// Require the image to wait until its last try, and to stay out after it
		if last := try == mostTries; exists(r.staged) == last || (m.Staged.Sum == fixture.NewerImageSum) == last || (m.Rejected.Sum == fixture.NewerImageSum) != last {
			t.Errorf("try %d: staged disk %t, staged %q, rejected %q, want the image staged up to try %d and rejected from then on", try, exists(r.staged), m.Staged.Sum, m.Rejected.Sum, mostTries)
		}
	}
}

// A new image that was slow once boots at the next start, and the VM keeps it with its tries forgotten.
func TestAnImageSlowOnceBootsAtTheNextStart(t *testing.T) {
	dir, r := aVMFolder(t, fixture.ImageSum)
	stageReply(t, dir, r)
	_ = bootRoot(t.Context(), dir, r, failing(r, errSlow), up)

	err := bootRoot(t.Context(), dir, r, up, up)

	disk, image := booted(t, dir, r)
	m, _ := readMachine(dir)
	// Require the new disk booted, with nothing left of its trial
	if err != nil || disk != fixture.Reply || image != fixture.NewerImageSum || m.Tries != 0 || m.Rejected.Sum != "" || exists(r.fallback) || exists(r.staged) {
		t.Errorf("bootRoot() = %v, boots %q of %s after %d tries, rejects %q, want %q of %s", err, disk, image, m.Tries, m.Rejected.Sum, fixture.Reply, fixture.NewerImageSum)
	}
}

// A newer image staged while a slow one is on trial keeps its place, and the slow one goes.
func TestANewerImageTakesThePlaceOfASlowOne(t *testing.T) {
	dir, r := aVMFolder(t, fixture.ImageSum)
	stageReply(t, dir, r)
	ctx, end := context.WithCancel(t.Context())
	// Leave the trial to the next start, as a start its caller ends does
	_ = bootRoot(ctx, dir, r, func(context.Context) error { end(); return errSlow }, up)
	// Stop when the newer image fails to stage
	if _, err := stageRoot(dir, r, filepath.Join(dir, testData), Base{Sum: fixture.LatestImageSum}, func(path string, _ int64) error {
		return os.WriteFile(path, nil, 0o600)
	}); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	err := bootRoot(t.Context(), dir, r, failing(r, errSlow), up)

	disk, _ := booted(t, dir, r)
	staged, _ := os.ReadFile(r.staged)
	m, _ := readMachine(dir)
	// Require the earlier disk booted and the newest image waiting alone
	if !errors.Is(err, ErrRolledBack) || disk != fixture.Message || !exists(r.staged) || len(staged) != 0 || m.Staged.Sum != fixture.LatestImageSum || m.Tries != 0 {
		t.Errorf("bootRoot() = %v, boots %q, staged %q with %q after %d tries, want %q booted and %s staged", err, disk, m.Staged.Sum, staged, m.Tries, fixture.Message, fixture.LatestImageSum)
	}
}

// A slow image's revert cut off once the fallback moved back leaves the image staged for its next try.
func TestASlowImagesCutOffRevertKeepsItsNextTry(t *testing.T) {
	dir, r := aVMFolder(t, fixture.ImageSum)
	keepMachine(t, dir, Machine{Name: fixture.VMName, Image: Base{Sum: fixture.NewerImageSum}, Fallback: Base{Sum: fixture.ImageSum}})
	// Stop when the slow image's disk fails to appear
	if err := os.WriteFile(r.staged, []byte(fixture.Reply), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	err := settle(dir, r)

	m, _ := readMachine(dir)
	// Require the earlier image booted and the slow one staged with its try counted
	if err != nil || m.Image.Sum != fixture.ImageSum || m.Staged.Sum != fixture.NewerImageSum || m.Tries != 1 || m.Rejected.Sum != "" || !exists(r.staged) {
		t.Errorf("settle() = %v, boots %s, staged %q after %d tries, rejects %q, want %s booted and %s staged after 1", err, m.Image.Sum, m.Staged.Sum, m.Tries, m.Rejected.Sum, fixture.ImageSum, fixture.NewerImageSum)
	}
}

// An image that failed to come up on a VM is turned away by the next stage.
func TestAnImageThatFailedToComeUpStaysOut(t *testing.T) {
	dir, r := aVMFolder(t, fixture.ImageSum)
	stageReply(t, dir, r)
	starts := 0
	_ = bootRoot(t.Context(), dir, r, func(context.Context) error {
		starts++
		// Fail the first start, the new image's
		if starts == 1 {
			return errHang
		}
		return nil
	}, up)

	staged, err := stageRoot(dir, r, filepath.Join(dir, testData), Base{Sum: fixture.NewerImageSum}, func(string, int64) error {
		t.Fatal("the stage made a disk")
		return nil
	})

	// Require the image turned away
	if !errors.Is(err, ErrRejected) || staged || exists(r.staged) {
		t.Errorf("stageRoot() = %t, %v, want ErrRejected and no staged disk", staged, err)
	}
}

// A VM made before its folder recorded its image falls back to that image, unrecorded again.
func TestAVMWithAnUnrecordedImageFallsBackToIt(t *testing.T) {
	dir, r := aVMFolder(t, "")
	stageReply(t, dir, r)
	starts := 0
	start := func(context.Context) error {
		starts++
		// Fail the first start, the new image's
		if starts == 1 {
			return errHang
		}
		return nil
	}

	err := bootRoot(t.Context(), dir, r, start, up)

	// Require the earlier disk booted with its image unrecorded
	disk, image := booted(t, dir, r)
	if !errors.Is(err, ErrRolledBack) || disk != fixture.Message || image != "" {
		t.Errorf("bootRoot() = %v, boots %q of %q, want %q unrecorded", err, disk, image, fixture.Message)
	}
}

// TestNewImageNamesAnImageTheVMTakes checks that the release's image counts as new for a VM that neither boots it nor
// has its disk staged, and that a VM yet to be made, or one the image failed to come up on, takes none.
func TestNewImageNamesAnImageTheVMTakes(t *testing.T) {
	cases := []struct {
		name    string
		machine *Machine
		disk    bool
		want    bool
		err     error
	}{
		{"absent", nil, false, false, ErrAbsent},
		{"rejected", &Machine{Image: Base{Sum: fixture.ImageSum}, Rejected: Base{Sum: fixture.NewerImageSum}}, false, false, ErrRejected},
		{"booted", &Machine{Image: Base{Sum: fixture.NewerImageSum}}, false, false, nil},
		{"staged", &Machine{Image: Base{Sum: fixture.ImageSum}, Staged: Base{Sum: fixture.NewerImageSum}}, true, false, nil},
		{"staged, disk gone", &Machine{Image: Base{Sum: fixture.ImageSum}, Staged: Base{Sum: fixture.NewerImageSum}}, false, true, nil},
		{"new", &Machine{Image: Base{Sum: fixture.ImageSum}}, false, true, nil},
	}
	// Ask each VM about the release's image
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("XDG_DATA_HOME", t.TempDir())
			image := filepath.Join(t.TempDir(), "base.raw")
			t.Setenv(imageSetting, image)
			// Stop when the release's checksum fails to write
			if err := os.WriteFile(image+".sha256", []byte(fixture.NewerImageSum+"  base.raw\n"), 0o600); err != nil {
				t.Fatalf("Setup: %v", err)
			}
			// Record the VM where the case has one
			if c.machine != nil {
				dir := vmDir(fixture.VMName)
				// Stop when the VM's folder fails to make
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatalf("Setup: %v", err)
				}
				c.machine.Name = fixture.VMName
				keepMachine(t, dir, *c.machine)
			}
			// Stage the disk where the case has one
			if c.disk {
				// Stop when the staged disk fails to write
				if err := os.WriteFile(rootsIn(vmDir(fixture.VMName), testRoot).staged, nil, 0o600); err != nil {
					t.Fatalf("Setup: %v", err)
				}
			}
			got, err := newImage(context.Background(), fixture.VMName, testRoot)
			// Fail on an answer other than the case's
			if got != c.want || !errors.Is(err, c.err) {
				t.Errorf("newImage = %v, %v, want %v, %v", got, err, c.want, c.err)
			}
		})
	}
}

// TestWaitingNamesTheStagedImage checks that a VM with a staged disk names the time its record gives the stage and the
// urgent fix the record names, and that one without a staged disk, or whose staged disk is gone, has none waiting.
func TestWaitingNamesTheStagedImage(t *testing.T) {
	at := time.Date(2026, time.December, 31, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name    string
		machine *Machine
		disk    bool
		want    Waiting
		err     error
	}{
		{"absent", nil, false, Waiting{}, ErrAbsent},
		{"current", &Machine{Image: Base{Sum: fixture.ImageSum}}, false, Waiting{}, nil},
		{"staged", &Machine{Image: Base{Sum: fixture.ImageSum}, Staged: Base{Sum: fixture.NewerImageSum}, StagedAt: at}, true, Waiting{Since: at}, nil},
		{"staged, urgent", &Machine{Image: Base{Sum: fixture.ImageSum}, Staged: Base{Sum: fixture.NewerImageSum}, StagedAt: at, Urgent: fixture.Reason}, true, Waiting{Since: at, Urgent: fixture.Reason}, nil},
		{"staged, disk gone", &Machine{Image: Base{Sum: fixture.ImageSum}, Staged: Base{Sum: fixture.NewerImageSum}, StagedAt: at, Urgent: fixture.Reason}, false, Waiting{}, nil},
	}
	// Ask each VM whether an image waits
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("XDG_DATA_HOME", t.TempDir())
			dir := vmDir(fixture.VMName)
			// Record the VM where the case has one
			if c.machine != nil {
				// Stop when the VM's folder fails to make
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatalf("Setup: %v", err)
				}
				c.machine.Name = fixture.VMName
				keepMachine(t, dir, *c.machine)
			}
			// Stage the disk where the case has one
			if c.disk {
				// Stop when the staged disk fails to write
				if err := os.WriteFile(rootsIn(dir, testRoot).staged, nil, 0o600); err != nil {
					t.Fatalf("Setup: %v", err)
				}
			}
			got, err := waiting(fixture.VMName, testRoot)
			// Fail on an answer other than the case's
			if !got.Since.Equal(c.want.Since) || got.Urgent != c.want.Urgent || !errors.Is(err, c.err) {
				t.Errorf("waiting = %v, %v, want %v, %v", got, err, c.want, c.err)
			}
		})
	}
}

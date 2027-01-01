//go:build linux || darwin || windows

package vm

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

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
		writeMachine(dir, Machine{Name: fixture.VMName, Image: image}),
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
	_, err := stageRoot(dir, r, filepath.Join(dir, testData), fixture.NewerImageSum, func(path string) error {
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
	return string(disk), m.Image
}

// up is a start whose guest comes up.
func up(context.Context) error { return nil }

// errHang is a guest that fails to come up.
var errHang = errors.New("the guest is yet to say it is up")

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

	staged, err := stageRoot(dir, r, filepath.Join(dir, testData), fixture.ImageSum, func(string) error {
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

	staged, err := stageRoot(dir, r, filepath.Join(dir, testData), fixture.NewerImageSum, func(path string) error {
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

// A swap cut off once the fallback appeared starts over from the earlier disk at the next start.
func TestASwapCutOffBeforeTheMoveStartsOver(t *testing.T) {
	dir, r := aVMFolder(t, fixture.ImageSum)
	stageReply(t, dir, r)
	_ = os.Link(r.boot, r.fallback)

	err := bootRoot(t.Context(), dir, r, up, up)

	// Require the new disk booted and kept
	disk, image := booted(t, dir, r)
	if err != nil || disk != fixture.Reply || image != fixture.NewerImageSum || exists(r.fallback) {
		t.Errorf("bootRoot() = %v, boots %q of %s, fallback %t, want %q of %s", err, disk, image, exists(r.fallback), fixture.Reply, fixture.NewerImageSum)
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

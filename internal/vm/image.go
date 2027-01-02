//go:build linux || darwin || windows

package vm

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// unrecorded names the image of a VM made before its folder recorded its image.
const unrecorded = "unrecorded"

// mostTries is how many starts a new image that is slow to come up gets before the VM takes it no more, the attempts
// RAUC gives a slot in rauc/rauc v1.15.2 contrib/uboot.sh L6-35. An image whose VM ends gets one.
const mostTries = 3

// roots names a VM's root disks in its folder: the disk it boots, the disk of a new image staged to take its place, and
// the disk a trial of a new image keeps to fall back on.
type roots struct {
	boot, staged, fallback string
}

// rootsIn names the root disks of the VM in a folder, the disk it boots under the engine's file name.
func rootsIn(dir, file string) roots {
	ext := filepath.Ext(file)
	stem := strings.TrimSuffix(file, ext)
	return roots{
		boot:     filepath.Join(dir, file),
		staged:   filepath.Join(dir, stem+".staged"+ext),
		fallback: filepath.Join(dir, stem+".fallback"+ext),
	}
}

// stage makes a VM's root disk from the running release's current base image, which base hands back in place, beside
// the disk the VM boots under the engine's file name, with the machine's disk size, so the VM takes the new image at its
// next start. It reports whether a new image waits.
func stage(ctx context.Context, name, file, data string, base func(context.Context) (string, Base, error), write func(base, path string, size int64) error) (bool, error) {
	dir := vmDir(name)
	// Turn away a VM yet to be created
	if _, err := os.Stat(filepath.Join(dir, machineFile)); errors.Is(err, fs.ErrNotExist) {
		return false, fmt.Errorf("%w: %s", ErrAbsent, name)
	}
	image, b, err := base(ctx)
	// Hand back a base image out of reach
	if err != nil {
		return false, err
	}
	return stageRoot(dir, rootsIn(dir, file), filepath.Join(dir, data), b, func(path string, size int64) error {
		return write(image, path, size)
	})
}

// newImage reports whether the running release's current base image is, for a VM whose root disk is the file named, one
// other than the image it boots or has staged, which a stage then readies for the VM's next start. An image that failed
// to come up on the VM before hands back ErrRejected, and an earlier revision than the VM's hands back
// ErrEarlierRevision.
func newImage(ctx context.Context, name, file string) (bool, error) {
	dir := vmDir(name)
	m, err := machineOf(dir, rootsIn(dir, file))
	// Turn away a VM yet to be created
	if errors.Is(err, fs.ErrNotExist) {
		return false, fmt.Errorf("%w: %s", ErrAbsent, name)
	}
	// Hand back a machine that fails to read
	if err != nil {
		return false, err
	}
	s, err := currentImage(ctx)
	// Hand back an image out of reach
	if err != nil {
		return false, err
	}
	return wants(m, s.base)
}

// waiting reads what a VM's record says of the root disk it takes at its next start.
func waiting(name, file string) (Waiting, error) {
	dir := vmDir(name)
	m, err := machineOf(dir, rootsIn(dir, file))
	// Turn away a VM yet to be created
	if errors.Is(err, fs.ErrNotExist) {
		return Waiting{}, fmt.Errorf("%w: %s", ErrAbsent, name)
	}
	return m.waiting(), err
}

// waiting is what the record says of the root disk the VM takes at its next start.
func (m Machine) waiting() Waiting {
	return Waiting{Since: m.StagedAt, Urgent: m.Urgent}
}

// unstage forgets the staged image with everything the record says of it.
func (m *Machine) unstage() {
	m.Staged, m.StagedAt, m.Urgent = Base{}, time.Time{}, ""
}

// machineOf reads the machine a VM's folder records, with a staged image whose disk is gone read as unstaged.
func machineOf(dir string, r roots) (Machine, error) {
	m, err := readMachine(dir)
	// Read a staged image whose disk is gone as unstaged
	if err == nil && !exists(r.staged) {
		m.unstage()
	}
	return m, err
}

// wants reports whether a VM takes a base image as a new image: one whose checksum differs from the image it boots or
// has staged. It turns away an image that failed to come up on the VM before with ErrRejected, and an earlier revision
// of the release than the one the VM boots or has staged with ErrEarlierRevision.
func wants(m Machine, b Base) (bool, error) {
	switch {
	// Turn away an image that failed to come up on the VM
	case b.Sum == m.Rejected.Sum:
		return false, ErrRejected
	// Leave a VM that boots the image or has it staged as it is
	case b.Sum == m.Image.Sum || b.Sum == m.Staged.Sum:
		return false, nil
	// Turn away an earlier revision of the release
	case b.before(m.Image) || b.before(m.Staged):
		return false, ErrEarlierRevision
	}
	return true, nil
}

// stageRoot makes a VM's root disk from a base image beside the disk the VM boots, so the
// VM takes the new image at its next start. It reports whether a new image waits, and leaves a VM that boots the image
// already, or has it staged, as it is. A VM without a data disk keeps its image, and one the image failed to come up on
// turns it away.
func stageRoot(dir string, r roots, data string, b Base, write func(path string, size int64) error) (bool, error) {
	m, err := machineOf(dir, r)
	// Hand back a machine that fails to read
	if err != nil {
		return false, err
	}
	want, err := wants(m, b)
	// Leave a VM that boots the image or has it staged as it is, and hand back an image it turns away
	if err != nil || !want {
		return err == nil && b.Sum == m.Staged.Sum, err
	}
	// Refuse a VM whose root disk holds the home's data
	if !exists(data) {
		return false, ErrNoDataDisk
	}
	// Hand back a disk that fails to appear
	if err := write(r.staged, m.Disk); err != nil {
		return false, err
	}
	m.unstage()
	m.Staged, m.StagedAt, m.Tries = b, time.Now().UTC(), 0
	return true, writeMachine(dir, m)
}

// bootRoot starts a VM through its engine, trying a staged image first, in the way of an A/B update with the two roots
// as files side by side. The staged disk takes the booted one's place, which stays as the fallback until the guest says
// it is up. Where the guest of the new image fails to come up, its VM ending first or its ready line missing for the
// whole ready wait, the VM stops and boots again from the fallback, and the start hands back ErrRolledBack. A guest that
// was only silent leaves its image staged for another try at the next start, up to its last one. A start the caller
// ends, or one that fails before the guest can be judged, keeps the trial for the next start.
func bootRoot(ctx context.Context, dir string, r roots, start, stop func(context.Context) error) error {
	// Hand back a step a cut-off start left that fails to finish
	if err := settle(dir, r); err != nil {
		return err
	}
	// Hand back a staged disk that fails to take the booted one's place
	if err := swap(dir, r); err != nil {
		return err
	}
	err := start(ctx)
	// Finish a start that tries no new image, or one the caller ends
	if !exists(r.fallback) || ctx.Err() != nil {
		return err
	}
	// Keep the new image once its guest is up
	if err == nil {
		return keep(dir, r)
	}
	var failed notUp
	// Keep the trial for the next start where the start failed before the guest could be judged, so a failure of this
	// machine never rolls a new image back
	if !errors.As(err, &failed) {
		return err
	}
	return revert(ctx, dir, r, failed.slow, err, start, stop)
}

// swap moves a staged disk into the booted disk's place and keeps the booted one as the fallback, where no trial of an
// earlier image runs. The fallback appears before the staged disk moves, so the VM keeps a disk to boot at every step.
func swap(dir string, r roots) error {
	// Keep the booted disk while a trial of it runs, or while no image waits
	if exists(r.fallback) || !exists(r.staged) {
		return nil
	}
	m, err := readMachine(dir)
	// Hand back a machine that fails to read
	if err != nil {
		return err
	}
	// Hand back a fallback that fails to appear
	if err := os.Link(r.boot, r.fallback); err != nil {
		return err
	}
	// Hand back a staged disk that fails to move
	if err := os.Rename(r.staged, r.boot); err != nil {
		return err
	}
	m.Fallback, m.Image = recorded(m.Image), m.Staged
	m.unstage()
	return writeMachine(dir, m)
}

// keep drops the fallback of a new image whose guest came up, the record first, so a cut-off keep reads as done.
func keep(dir string, r roots) error {
	m, err := readMachine(dir)
	// Hand back a machine that fails to read
	if err != nil {
		return err
	}
	m.Fallback, m.Tries = Base{}, 0
	// Hand back a machine that fails to keep
	if err := writeMachine(dir, m); err != nil {
		return err
	}
	return os.Remove(r.fallback)
}

// revert stops a VM whose new image failed to come up, moves the fallback back into the booted disk's place and starts
// the VM again, handing back the image's failure with ErrRolledBack. An image that was only slow, with tries left, is
// staged again first, its disk linked beside the booted one, so the VM keeps a disk to boot at every step.
func revert(ctx context.Context, dir string, r roots, slow bool, failed error, start, stop func(context.Context) error) error {
	failed = fmt.Errorf("%w: %w", ErrRolledBack, failed)
	// Hand back a VM that fails to stop, its trial kept for the next start
	if err := stop(ctx); err != nil {
		return errors.Join(failed, err)
	}
	m, err := readMachine(dir)
	// Hand back a machine that fails to read
	if err != nil {
		return errors.Join(failed, err)
	}
	next := "the VM takes the new image no more"
	// Keep the disk of a slow image with tries left for the next start, where no newer image waits for it
	if slow && m.Tries+1 < mostTries && !exists(r.staged) {
		// Hand back a disk that fails to stay beside the booted one
		if err := os.Link(r.boot, r.staged); err != nil {
			return errors.Join(failed, err)
		}
		next = fmt.Sprintf("the VM's next start tries the new image again, %d of %d tries used", m.Tries+1, mostTries)
	}
	failed = fmt.Errorf("%w, and %s", failed, next)
	// Hand back a fallback that fails to move back
	if err := os.Rename(r.fallback, r.boot); err != nil {
		return errors.Join(failed, err)
	}
	m.reverted(exists(r.staged))
	// Hand back a machine that fails to keep
	if err := writeMachine(dir, m); err != nil {
		return errors.Join(failed, err)
	}
	return errors.Join(failed, start(ctx))
}

// reverted records the fallback as the image the VM boots again, and the image on trial as staged for another try where
// the staged disk is its own, which no record names yet, or as the one the VM takes no more.
func (m *Machine) reverted(staged bool) {
	again := staged && m.Staged.Sum == ""
	tried := m.Image
	m.Image, m.Fallback = unrecord(m.Fallback), Base{}
	// Count the try of an image that gets another
	if again {
		m.Staged, m.StagedAt, m.Tries = tried, time.Now().UTC(), m.Tries+1
		return
	}
	m.Rejected, m.Tries = tried, 0
}

// settle finishes the step a cut-off stage, swap, keep or revert left, read from the disks in a VM's folder and the
// images its machine records, so every start begins from a whole state.
func settle(dir string, r roots) error {
	m, err := readMachine(dir)
	// Hand back a machine that fails to read
	if err != nil {
		return err
	}
	fallback, staged := exists(r.fallback), exists(r.staged)
	// Finish the step the disks and the record show as cut off
	switch {
	// Drop a fallback that shares the booted disk's file, a swap cut off before the staged disk moved
	case fallback && sameFile(r.boot, r.fallback):
		return os.Remove(r.fallback)
	// Record a swap cut off once the staged disk moved
	case fallback && !staged && m.Staged.Sum != "":
		m.Fallback, m.Image = recorded(m.Image), m.Staged
		m.unstage()
	// Drop a fallback whose record is gone, a keep cut off once recorded
	case fallback && m.Fallback.Sum == "":
		return os.Remove(r.fallback)
	// Record a revert cut off once the fallback moved back
	case !fallback && m.Fallback.Sum != "":
		m.reverted(staged)
	// Drop a staged disk without its record, a stage cut off before it recorded the disk's image
	case staged && m.Staged.Sum == "":
		return os.Remove(r.staged)
	default:
		return nil
	}
	return writeMachine(dir, m)
}

// recorded names an image for the record, a VM's unrecorded image by a checksum of its own.
func recorded(image Base) Base {
	// Name an image the VM's folder has yet to record
	if image.Sum == "" {
		return Base{Sum: unrecorded}
	}
	return image
}

// unrecord reads an image from the record, an unrecorded image as empty.
func unrecord(image Base) Base {
	// Read an unrecorded image as empty
	if image.Sum == unrecorded {
		return Base{}
	}
	return image
}

// exists reports whether a file is in place.
func exists(path string) bool {
	_, err := os.Stat(path)
	return !errors.Is(err, fs.ErrNotExist)
}

// sameFile reports whether two paths name one file.
func sameFile(a, b string) bool {
	x, errA := os.Stat(a)
	y, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(x, y)
}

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

	"github.com/agentic-software-engineers/o3s/internal/fetch"
)

// ErrRolledBack marks a VM whose new image failed to come up, which runs its earlier image again.
var ErrRolledBack = errors.New("the VM's new image failed to come up, so the VM runs its earlier image again")

// ErrRejected marks an image that failed to come up on a VM before, which the VM takes no more.
var ErrRejected = errors.New("the release's image failed to come up on the VM before, so the VM keeps its image")

// ErrNoDataDisk marks a VM that keeps the home's data on its root disk, which a new image would take with it.
var ErrNoDataDisk = errors.New("the VM keeps the home's data on its root disk, so its image stays as it is")

// unrecorded names the image of a VM made before its folder recorded its image.
const unrecorded = "unrecorded"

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

// stage makes a VM's root disk from the running release's base image, which base hands back with its checksum, beside
// the disk the VM boots under the engine's file name, with the machine's disk size, so the VM takes the new image at its
// next start. It reports whether a new image waits.
func stage(ctx context.Context, name, file, data string, base func(context.Context) (string, string, error), write func(base, path string, size int64) error) (bool, error) {
	dir := vmDir(name)
	// Turn away a VM yet to be created
	if _, err := os.Stat(filepath.Join(dir, machineFile)); errors.Is(err, fs.ErrNotExist) {
		return false, fmt.Errorf("%w: %s", ErrAbsent, name)
	}
	image, sum, err := base(ctx)
	// Hand back a base image out of reach
	if err != nil {
		return false, err
	}
	return stageRoot(dir, rootsIn(dir, file), filepath.Join(dir, data), sum, func(path string, size int64) error {
		return write(image, path, size)
	})
}

// newImage reports whether the running release ships a VM, whose root disk is the file named, a base image other than the
// one it boots or has staged, which a stage then readies for the VM's next start. An image that failed to come up on the
// VM before hands back ErrRejected.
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
	url, err := imageURL()
	// Hand back an image that stays unnamed
	if err != nil {
		return false, err
	}
	sum, err := fetch.Checksum(ctx, url+".sha256")
	// Hand back an image whose checksum is out of reach
	if err != nil {
		return false, err
	}
	return wants(m, sum)
}

// staged reads when the root disk a VM takes at its next start was staged, the zero time where none waits.
func staged(name, file string) (time.Time, error) {
	dir := vmDir(name)
	r := rootsIn(dir, file)
	m, err := machineOf(dir, r)
	// Turn away a VM yet to be created
	if errors.Is(err, fs.ErrNotExist) {
		return time.Time{}, fmt.Errorf("%w: %s", ErrAbsent, name)
	}
	// Hand back a machine that fails to read, and the zero time for a VM without a staged image
	if err != nil || m.Staged == "" {
		return time.Time{}, err
	}
	info, err := os.Stat(r.staged)
	// Hand back a staged disk that fails to read
	if err != nil {
		return time.Time{}, err
	}
	return info.ModTime(), nil
}

// machineOf reads the machine a VM's folder records, with a staged image whose disk is gone read as unstaged.
func machineOf(dir string, r roots) (Machine, error) {
	m, err := readMachine(dir)
	// Read a staged image whose disk is gone as unstaged
	if err == nil && !exists(r.staged) {
		m.Staged = ""
	}
	return m, err
}

// wants reports whether a VM takes a base image, known by its checksum, as a new image: one other than the image it
// boots or has staged, and turned away with ErrRejected where it failed to come up on the VM before.
func wants(m Machine, sum string) (bool, error) {
	// Turn away an image that failed to come up on the VM
	if sum == m.Rejected {
		return false, ErrRejected
	}
	return sum != m.Image && sum != m.Staged, nil
}

// stageRoot makes a VM's root disk from a base image, known by the base's checksum, beside the disk the VM boots, so the
// VM takes the new image at its next start. It reports whether a new image waits, and leaves a VM that boots the image
// already, or has it staged, as it is. A VM without a data disk keeps its image, and one the image failed to come up on
// turns it away.
func stageRoot(dir string, r roots, data, sum string, write func(path string, size int64) error) (bool, error) {
	m, err := machineOf(dir, r)
	// Hand back a machine that fails to read
	if err != nil {
		return false, err
	}
	want, err := wants(m, sum)
	// Leave a VM that boots the image or has it staged as it is, and hand back an image it turns away
	if err != nil || !want {
		return err == nil && sum == m.Staged, err
	}
	// Refuse a VM whose root disk holds the home's data
	if !exists(data) {
		return false, ErrNoDataDisk
	}
	// Hand back a disk that fails to appear
	if err := write(r.staged, m.Disk); err != nil {
		return false, err
	}
	m.Staged = sum
	return true, writeMachine(dir, m)
}

// bootRoot starts a VM through its engine, trying a staged image first, in the way of an A/B update with the two roots
// as files side by side. The staged disk takes the booted one's place, which stays as the fallback until the guest says
// it is up. Where the new image fails to come up, the VM stops and boots again from the fallback, and the start hands
// back ErrRolledBack. A start the caller ends keeps the trial for the next start.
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
	return revert(ctx, dir, r, err, start, stop)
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
	m.Fallback, m.Image, m.Staged = recorded(m.Image), m.Staged, ""
	return writeMachine(dir, m)
}

// keep drops the fallback of a new image whose guest came up, the record first, so a cut-off keep reads as done.
func keep(dir string, r roots) error {
	m, err := readMachine(dir)
	// Hand back a machine that fails to read
	if err != nil {
		return err
	}
	m.Fallback = ""
	// Hand back a machine that fails to keep
	if err := writeMachine(dir, m); err != nil {
		return err
	}
	return os.Remove(r.fallback)
}

// revert stops a VM whose new image failed to come up, moves the fallback back into the booted disk's place and starts
// the VM again, handing back the image's failure with ErrRolledBack.
func revert(ctx context.Context, dir string, r roots, failed error, start, stop func(context.Context) error) error {
	failed = fmt.Errorf("%w: %w", ErrRolledBack, failed)
	// Hand back a VM that fails to stop, its trial kept for the next start
	if err := stop(ctx); err != nil {
		return errors.Join(failed, err)
	}
	// Hand back a fallback that fails to move back
	if err := os.Rename(r.fallback, r.boot); err != nil {
		return errors.Join(failed, err)
	}
	m, err := readMachine(dir)
	// Hand back a machine that fails to read
	if err != nil {
		return errors.Join(failed, err)
	}
	m.Rejected, m.Image, m.Fallback = m.Image, unrecord(m.Fallback), ""
	// Hand back a machine that fails to keep
	if err := writeMachine(dir, m); err != nil {
		return errors.Join(failed, err)
	}
	return errors.Join(failed, start(ctx))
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
	case fallback && !staged && m.Staged != "":
		m.Fallback, m.Image, m.Staged = recorded(m.Image), m.Staged, ""
	// Drop a fallback whose record is gone, a keep cut off once recorded
	case fallback && m.Fallback == "":
		return os.Remove(r.fallback)
	// Record a revert cut off once the fallback moved back
	case !fallback && m.Fallback != "":
		m.Rejected, m.Image, m.Fallback = m.Image, unrecord(m.Fallback), ""
	// Drop a staged disk without its record, a stage cut off before it recorded the disk's image
	case staged && m.Staged == "":
		return os.Remove(r.staged)
	default:
		return nil
	}
	return writeMachine(dir, m)
}

// recorded names an image for the record, a VM's unrecorded image by a name of its own.
func recorded(image string) string {
	// Name an image the VM's folder has yet to record
	if image == "" {
		return unrecorded
	}
	return image
}

// unrecord reads an image from the record, the name of an unrecorded image as empty.
func unrecord(image string) string {
	// Read the name of an unrecorded image as empty
	if image == unrecorded {
		return ""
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

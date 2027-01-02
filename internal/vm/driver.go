package vm

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/need"
	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// ErrOnMachine marks a step of a home's VM that the home's own machine runs, which a driver that keeps the home's files
// alone leaves to it.
var ErrOnMachine = errors.New("its VM runs with the o3s CLI on a machine")

// ErrRolledBack marks a VM whose new image failed to come up, which runs its earlier image again.
var ErrRolledBack = errors.New("the VM's new image failed to come up, so the VM runs its earlier image again")

// ErrUnattested marks an urgent mark its signer never attested, which marks nothing urgent.
var ErrUnattested = errors.New("its urgent mark fails to verify")

// ErrRejected marks an image that failed to come up on a VM before, which the VM takes no more.
var ErrRejected = errors.New("the release's image failed to come up on the VM before, so the VM keeps its image")

// ErrNoDataDisk marks a VM that keeps the home's data on its root disk, which a new image would take with it.
var ErrNoDataDisk = errors.New("the VM keeps the home's data on its root disk, so its image stays as it is")

// ErrEarlierRevision marks an image that is an earlier revision of the release than the one the VM boots or has staged,
// which the VM takes no more.
var ErrEarlierRevision = errors.New("the registry names an earlier revision of the release's image than the VM's, so the VM keeps its image")

// Driver runs a home's VM through its life, each VM known by its name, on one engine.
type Driver interface {
	Inspector
	// Engine names the engine the driver runs, the name a home's record carries.
	Engine() string
	// Needs names what this machine needs to run the engine, each met or missing, read before anything is written or
	// downloads. A missing need's error is ErrOnMachine where the home's own machine runs the VM.
	Needs() []need.Need
	// Create makes the VM's disk and seed, and gives a VM that already exists the machine's processors and memory for its
	// next start.
	Create(ctx context.Context, m Machine) error
	// Start boots the VM, which keeps running after the caller ends, and waits until the guest is up. A VM with a staged
	// image boots it, and boots its earlier image again where the new one fails to come up, handing back ErrRolledBack.
	Start(ctx context.Context, name string) error
	// NewImage reports whether the running release ships the VM a base image other than the one it boots or has staged,
	// and hands back ErrRejected for an image that failed to come up on the VM before.
	NewImage(ctx context.Context, name string) (bool, error)
	// Stage makes a root disk from the running release's base image beside the one the VM boots, which the VM takes at
	// its next start, its data disk kept. It reports whether a new image waits.
	Stage(ctx context.Context, name string) (bool, error)
	// Waiting reads what the VM's record says of the image it takes at its next start, without asking the registry.
	Waiting(ctx context.Context, name string) (Waiting, error)
	// CheckUrgent asks the registry what urgent fix of the running release's current image the staged one brings, records
	// the answer for Waiting and hands it back. A failure hands back what the record says beside it, and the fix of an
	// image that failed to come up on the VM before comes with ErrRejected.
	CheckUrgent(ctx context.Context, name string) (Waiting, error)
	// Exec runs a command in the VM with the given streams, and hands back the command's failure.
	Exec(ctx context.Context, name string, in io.Reader, out, errOut io.Writer, args ...string) error
	// Stop asks the VM to power off, waits for it, and ends it where it keeps running.
	Stop(ctx context.Context, name string) error
	// Delete stops the VM and removes every file it has.
	Delete(ctx context.Context, name string) error
	// Vsock is the host side of the VM's vsock device, on which the host serves each port and reaches the guest's.
	Vsock(name string) relay.VsockHost
}

// Check hands back what this machine lacks to run the driver's engine, as its first missing need names it, and nil where
// it meets every need.
func Check(d Driver) error {
	return need.Missing(d.Needs())
}

// Waiting is the image a VM takes at its next start.
type Waiting struct {
	// Since is when the image was staged, the zero time where none waits.
	Since time.Time
	// Urgent is what an urgent fix the image brings mends, as the last check found it, and empty where it found none.
	Urgent string
}

// Machine is what a home's VM is made with.
type Machine struct {
	// Name names the VM, its folder and its host name.
	Name string
	// CPUs is how many processors the VM sees.
	CPUs int
	// Memory and Disk are the sizes of the VM's memory and disk, in bytes.
	Memory, Disk int64
	// Data is the size of the disk that holds the home's data, in bytes, the default where empty. The disk only grows.
	Data int64
	// Image is the base image the VM's root disk comes from, empty for a VM made before its folder recorded it.
	Image Base `json:",omitzero"`
	// Staged is the base image of a root disk staged to take the booted one's place at the next start.
	Staged Base `json:",omitzero"`
	// StagedAt is when the staged root disk was made, the zero time where none waits.
	StagedAt time.Time `json:",omitzero"`
	// Urgent is what an urgent fix the staged image brings mends, as the last check found it, and empty where it found
	// none.
	Urgent string `json:",omitzero"`
	// Fallback is the base image of the root disk a trial of a new image keeps to fall back on.
	Fallback Base `json:",omitzero"`
	// Tries is how many starts the staged image, or the one on trial, was too slow to come up in.
	Tries int `json:",omitzero"`
	// Rejected is the last base image that failed to come up on the VM, which the VM takes no more.
	Rejected Base `json:",omitzero"`
}

// Base is a base image a VM's root disk comes from: its checksum, and the release and revision it was published as,
// both empty for an image the environment names.
type Base struct {
	// Sum is the SHA-256 checksum of the packed image.
	Sum string
	// Version is the release whose image it is, and Revision its number among that release's images.
	Version  string `json:",omitzero"`
	Revision int    `json:",omitzero"`
}

// before reports whether an image is an earlier revision of the same release than another. Revisions count within one
// release alone, so an image of another release, or one whose release stays unknown, comes before neither.
func (b Base) before(other Base) bool {
	return b.Version != "" && b.Version == other.Version && b.Revision < other.Revision
}

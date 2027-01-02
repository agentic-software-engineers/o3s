// Package size settles how much of a machine a home's VM and its cage take.
package size

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"strconv"
)

// The units memory reads in.
const (
	mib = 1 << 20
	gib = 1 << 30
)

// The most a home's VM takes of a host unless the home sets its own.
const (
	mostVMCPUs   = 4
	mostVMMemory = 4 * gib
)

// leastVMMemory is the least memory a home's VM takes, what its Ubuntu cloud image needs at the least in
// canonical/ubuntu-server-documentation 511468a docs/reference/installation/system-requirements.md L43.
const leastVMMemory = 1 * gib

// guestName is how a setting beyond a home's VM names it.
const guestName = "the home's VM"

// VMDisk is the size of a home's VM disk, which holds the system and takes up only what the guest writes, the home's
// data living on a disk of its own.
const VMDisk = 32 * gib

// Pids is the cage's process limit, room for a large build's processes and a ceiling that stops a runaway fork before
// it starves the VM.
const Pids = 2048

var (
	// ErrTooLarge marks a setting beyond what the machine offers.
	ErrTooLarge = errors.New("beyond what the machine offers")
	// ErrTooSmall marks a setting below the least the part it sizes takes.
	ErrTooSmall = errors.New("below what it takes at the least")
	// ErrUnknownMemory marks a host whose memory stays unknown, which asks for the memory in the settings.
	ErrUnknownMemory = errors.New(`this machine's memory stays unknown, set "vm": {"memory": "8GiB"} in o3s.json`)
	// ErrMemoryShape marks memory in a shape other than whole mebibytes or gibibytes.
	ErrMemoryShape = errors.New("memory takes a whole number of MiB or GiB, like 8GiB")
)

// Machine is what a machine offers: its processors, and its memory in bytes, zero where it stays unknown. Its name is
// how a setting beyond it names the machine, this machine where it stays empty.
type Machine struct {
	Name   string
	CPUs   int
	Memory int64
}

// named is how a setting beyond the machine names it.
func (m Machine) named() string {
	// Name an unnamed machine as the one o3s runs on
	if m.Name == "" {
		return "this machine"
	}
	return m.Name
}

// Settings are the limits a home sets, each zero where the home leaves it to the defaults.
type Settings struct {
	CPUs   int
	Memory int64
}

// Limits are the limits the cage runs within: processors, memory in bytes, and processes, each zero where the cage
// runs free of it.
type Limits struct {
	CPUs   int
	Memory int64
	Pids   int
}

// VMCPUs is how many processors a home's VM gets on a host: half the host's processors up to four, and one at the
// least, so the host keeps the rest for its own work, as Podman sizes its machine in podman-container-tools/container-libs
// 8f33576 common/pkg/config/default.go L273-276. The limit of four departs from Podman, so one home leaves a large host
// to the other homes and work on it, and follows lima-vm/lima v2.3.2 pkg/limayaml/defaults.go L115-121.
func VMCPUs(host int) int { return max(1, min(mostVMCPUs, host/2)) }

// VMMemory is how much memory a home's VM gets on a host: half the host's memory up to four gibibytes.
func VMMemory(host int64) int64 { return min(mostVMMemory, host/2) }

// Cage settles the cage's limits on the machine its stack runs on: the processors and memory the home sets, each
// shared with the machine where the home leaves it out, as Docker does, and the process limit.
func Cage(machine Machine, set Settings) (Limits, error) {
	// Hand back settings beyond the machine
	if err := within("resources", machine, set); err != nil {
		return Limits{}, err
	}
	return Limits{CPUs: set.CPUs, Memory: set.Memory, Pids: Pids}, nil
}

// VM settles what a home's VM takes of a host: the defaults, each replaced by the setting the home names. A part left to its
// default grows to what the home sets for its cage, so the VM holds the cage, as Kata Containers grows a VM by its
// containers' limits in kata-containers/kata-containers 4.5.0 src/runtime/pkg/oci/utils.go L1335-1339. The cage's part
// counts within the VM's here, where Kata adds it, since a cage may take its whole VM.
func VM(host Machine, set, cage Settings) (Machine, error) {
	// Hand back settings beyond the host
	if err := within("vm", host, set); err != nil {
		return Machine{}, err
	}
	// Leave the cage's processors out where the VM's own are set
	if set.CPUs > 0 {
		cage.CPUs = 0
	}
	// Leave the cage's memory out where the VM's own is set
	if set.Memory > 0 {
		cage.Memory = 0
	}
	// Hand back a cage the VM would grow beyond the host for
	if err := within("resources", host, cage); err != nil {
		return Machine{}, err
	}
	// Turn away memory below what the VM's image boots with
	if set.Memory > 0 && set.Memory < leastVMMemory {
		return Machine{}, fmt.Errorf("vm.memory asks for %s, where a VM takes at least %s: %w", FormatMemory(set.Memory), FormatMemory(leastVMMemory), ErrTooSmall)
	}
	// Ask for the memory where the host's stays unknown
	if set.Memory == 0 && host.Memory <= 0 {
		return Machine{}, ErrUnknownMemory
	}
	return Machine{
		CPUs:   cmp.Or(set.CPUs, max(VMCPUs(host.CPUs), cage.CPUs)),
		Memory: cmp.Or(set.Memory, max(VMMemory(host.Memory), cage.Memory)),
	}, nil
}

// Fits holds the cage's resources to the size the home sets for its VM, each part where the home sets both, as the
// guest holds them to the VM it boots.
func Fits(vm, cage Settings) error {
	return within("resources", Machine{Name: guestName, CPUs: cmp.Or(vm.CPUs, cage.CPUs), Memory: vm.Memory}, cage)
}

// within holds the settings o3s.json names under a setting to what a machine offers: its processors, the bound Docker
// holds a container's processors to in moby/moby docker-v29.10.1 daemon/daemon_unix.go L483-484, and its memory where
// the machine shows it.
func within(setting string, machine Machine, set Settings) error {
	// Turn away more processors than the machine offers
	if set.CPUs > machine.CPUs {
		return fmt.Errorf("%s.cpus asks for %d processors, where %s offers %d: %w", setting, set.CPUs, machine.named(), machine.CPUs, ErrTooLarge)
	}
	// Turn away more memory than the machine offers, where its memory is known
	if machine.Memory > 0 && set.Memory > machine.Memory {
		return fmt.Errorf("%s.memory asks for %s, where %s offers %s: %w", setting, FormatMemory(set.Memory), machine.named(), FormatMemory(machine.Memory), ErrTooLarge)
	}
	return nil
}

// memoryShape is how the settings write memory: a whole number of mebibytes or gibibytes.
var memoryShape = regexp.MustCompile(`^([1-9][0-9]*)(MiB|GiB)$`)

// ParseMemory reads memory the way the settings write it, in bytes.
func ParseMemory(s string) (int64, error) {
	m := memoryShape.FindStringSubmatch(s)
	// Turn away any other shape
	if m == nil {
		return 0, fmt.Errorf("%q: %w", s, ErrMemoryShape)
	}
	n, err := strconv.ParseInt(m[1], 10, 64)
	unit := int64(mib)
	// Read the larger unit
	if m[2] == "GiB" {
		unit = gib
	}
	// Turn away a size past what a number holds
	if err != nil || n > (1<<62)/unit {
		return 0, fmt.Errorf("%q: %w", s, ErrMemoryShape)
	}
	return n * unit, nil
}

// FormatMemory writes memory in the largest unit that holds it whole, mebibytes at the least.
func FormatMemory(b int64) string {
	// Name whole gibibytes in their unit
	if b%gib == 0 {
		return strconv.FormatInt(b/gib, 10) + "GiB"
	}
	return strconv.FormatInt(b/mib, 10) + "MiB"
}

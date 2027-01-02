package size_test

import (
	"errors"
	"runtime"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/size"
)

// gib is a gibibyte, the unit the memory tables read in.
const gib = 1 << 30

// A home's VM takes half the host's processors up to four, the default share, and one at the least.
func TestVMCPUsTakeTheDefaultShare(t *testing.T) {
	// Check each host size against its share
	for _, tc := range []struct{ host, want int }{{1, 1}, {2, 1}, {3, 1}, {4, 2}, {6, 3}, {8, 4}, {16, 4}} {
		// Require the default share of the host's processors
		if got := size.VMCPUs(tc.host); got != tc.want {
			t.Errorf("VMCPUs(%d) = %d, want %d", tc.host, got, tc.want)
		}
	}
}

// A home's VM takes half the host's memory up to four gibibytes, the default share.
func TestVMMemoryTakesTheDefaultShare(t *testing.T) {
	// Check each host size against its share
	for _, tc := range []struct{ host, want int64 }{{2 * gib, 1 * gib}, {6 * gib, 3 * gib}, {8 * gib, 4 * gib}, {64 * gib, 4 * gib}} {
		// Require the default share of the host's memory
		if got := size.VMMemory(tc.host); got != tc.want {
			t.Errorf("VMMemory(%d GiB) = %d, want %d", tc.host/gib, got, tc.want)
		}
	}
}

// Left to the defaults, the cage takes the process limit alone and shares the machine's processors and memory.
func TestCageTakesThePidsLimitByDefault(t *testing.T) {
	machine := size.Machine{CPUs: 8, Memory: 16 * gib}

	got, err := size.Cage(machine, size.Settings{})

	want := size.Limits{Pids: size.Pids}
	// Require the process limit alone
	if err != nil || got != want {
		t.Errorf("Cage() = %+v, %v, want %+v", got, err, want)
	}
}

// The settings give the cage exactly the limits they name.
func TestCageTakesTheSettings(t *testing.T) {
	machine := size.Machine{CPUs: 8, Memory: 16 * gib}

	got, err := size.Cage(machine, size.Settings{CPUs: 6, Memory: 12 * gib})

	want := size.Limits{CPUs: 6, Memory: 12 * gib, Pids: size.Pids}
	// Require the limits the settings name
	if err != nil || got != want {
		t.Errorf("Cage() = %+v, %v, want %+v", got, err, want)
	}
}

// Settings beyond what the machine offers are turned away.
func TestCageTurnsAwaySettingsBeyondTheMachine(t *testing.T) {
	machine := size.Machine{CPUs: 4, Memory: 8 * gib}
	// Size the cage with each setting beyond the machine
	for name, set := range map[string]size.Settings{"processors": {CPUs: 5}, "memory": {Memory: 9 * gib}} {
		_, err := size.Cage(machine, set)

		// Require the setting turned away
		if !errors.Is(err, size.ErrTooLarge) {
			t.Errorf("Cage(%s) = %v, want %v", name, err, size.ErrTooLarge)
		}
	}
}

// A machine whose memory stays unknown takes the memory the settings name.
func TestCageTakesMemoryTheMachineHides(t *testing.T) {
	machine := size.Machine{CPUs: 4}

	got, err := size.Cage(machine, size.Settings{Memory: 2 * gib})

	// Require the setting taken
	if err != nil || got.Memory != 2*gib {
		t.Errorf("Cage() = %+v, %v, want a memory limit of 2 GiB", got, err)
	}
}

// Left to the defaults, a home's VM takes the default share of the host.
func TestVMTakesTheDefaultShare(t *testing.T) {
	host := size.Machine{CPUs: 16, Memory: 32 * gib}

	got, err := size.VM(host, size.Settings{}, size.Settings{})

	want := size.Machine{CPUs: 4, Memory: 4 * gib}
	// Require the default share
	if err != nil || got != want {
		t.Errorf("VM() = %+v, %v, want %+v", got, err, want)
	}
}

// The settings give a home's VM exactly the processors and memory they name.
func TestVMTakesTheSettings(t *testing.T) {
	host := size.Machine{CPUs: 16, Memory: 32 * gib}

	got, err := size.VM(host, size.Settings{CPUs: 8, Memory: 12 * gib}, size.Settings{})

	want := size.Machine{CPUs: 8, Memory: 12 * gib}
	// Require the size the settings name
	if err != nil || got != want {
		t.Errorf("VM() = %+v, %v, want %+v", got, err, want)
	}
}

// A home's VM holds the processors the home sets for its cage where its own stay unset, up to the host's.
func TestVMHoldsTheCagesProcessors(t *testing.T) {
	host := size.Machine{CPUs: 4, Memory: 8 * gib}
	cases := map[string]struct {
		vm, cage, want int
		err            string
	}{
		"cage unset":             {want: 2},
		"cage below the default": {cage: 1, want: 2},
		"cage at the default":    {cage: 2, want: 2},
		"cage above the default": {cage: 4, want: 4},
		"VM set":                 {vm: 3, cage: 2, want: 3},
		"cage above the host":    {cage: 5, err: "resources.cpus asks for 5 processors, where this machine offers 4: " + size.ErrTooLarge.Error()},
	}
	// Size the VM for each cage
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := size.VM(host, size.Settings{CPUs: c.vm}, size.Settings{CPUs: c.cage})

			// Require the processors that hold the cage, or the cage's setting named
			if got.CPUs != c.want || (c.err == "") != (err == nil) || err != nil && err.Error() != c.err {
				t.Errorf("VM() = %+v, %v, want %d processors and %q", got, err, c.want, c.err)
			}
		})
	}
}

// A home's VM holds the memory the home sets for its cage where its own stays unset, up to the host's.
func TestVMHoldsTheCagesMemory(t *testing.T) {
	host := size.Machine{CPUs: 4, Memory: 16 * gib}
	cases := map[string]struct {
		vm, cage, want int64
		err            string
	}{
		"cage unset":             {want: 4 * gib},
		"cage below the default": {cage: 2 * gib, want: 4 * gib},
		"cage at the default":    {cage: 4 * gib, want: 4 * gib},
		"cage above the default": {cage: 8 * gib, want: 8 * gib},
		"VM set":                 {vm: 6 * gib, cage: 2 * gib, want: 6 * gib},
		"cage above the host":    {cage: 17 * gib, err: "resources.memory asks for 17GiB, where this machine offers 16GiB: " + size.ErrTooLarge.Error()},
	}
	// Size the VM for each cage
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := size.VM(host, size.Settings{Memory: c.vm}, size.Settings{Memory: c.cage})

			// Require the memory that holds the cage, or the cage's setting named
			if got.Memory != c.want || (c.err == "") != (err == nil) || err != nil && err.Error() != c.err {
				t.Errorf("VM() = %+v, %v, want %s and %q", got, err, size.FormatMemory(c.want), c.err)
			}
		})
	}
}

// Settings beyond what the host offers are turned away.
func TestVMTurnsAwaySettingsBeyondTheHost(t *testing.T) {
	host := size.Machine{CPUs: 4, Memory: 8 * gib}
	// Size the VM with each setting beyond the host
	for name, set := range map[string]size.Settings{"processors": {CPUs: 5}, "memory": {Memory: 9 * gib}} {
		_, err := size.VM(host, set, size.Settings{})

		// Require the setting turned away
		if !errors.Is(err, size.ErrTooLarge) {
			t.Errorf("VM(%s) = %v, want %v", name, err, size.ErrTooLarge)
		}
	}
}

// A host whose memory stays unknown asks for the memory in the settings, and takes it once set.
func TestVMAsksForMemoryTheHostHides(t *testing.T) {
	host := size.Machine{CPUs: 4}

	_, unset := size.VM(host, size.Settings{}, size.Settings{})
	got, set := size.VM(host, size.Settings{Memory: 2 * gib}, size.Settings{})

	// Require the memory asked for, and taken once set
	if !errors.Is(unset, size.ErrUnknownMemory) || set != nil || got.Memory != 2*gib {
		t.Errorf("VM() = %v unset, %+v, %v once set, want %v and then the setting", unset, got, set, size.ErrUnknownMemory)
	}
}

// Memory reads in whole mebibytes or gibibytes, the way the settings write it.
func TestParseMemoryReadsTheSettingsUnits(t *testing.T) {
	// Read each size the settings write
	for _, tc := range []struct {
		in   string
		want int64
	}{{"512MiB", 512 << 20}, {"8GiB", 8 * gib}} {
		got, err := size.ParseMemory(tc.in)

		// Require the size in bytes
		if err != nil || got != tc.want {
			t.Errorf("ParseMemory(%q) = %d, %v, want %d", tc.in, got, err, tc.want)
		}
	}
}

// Memory in any other shape is turned away.
func TestParseMemoryTurnsAwayOtherShapes(t *testing.T) {
	// Read each other shape
	for _, in := range []string{"", "8", "8G", "8gib", "0GiB", "1.5GiB", "-1GiB"} {
		_, err := size.ParseMemory(in)

		// Require the shape turned away
		if !errors.Is(err, size.ErrMemoryShape) {
			t.Errorf("ParseMemory(%q) = %v, want %v", in, err, size.ErrMemoryShape)
		}
	}
}

// Memory reads back in the largest unit that holds it whole.
func TestFormatMemoryNamesTheLargestWholeUnit(t *testing.T) {
	// Format each size
	for _, tc := range []struct {
		in   int64
		want string
	}{{8 * gib, "8GiB"}, {1536 << 20, "1536MiB"}} {
		// Require the size in its unit
		if got := size.FormatMemory(tc.in); got != tc.want {
			t.Errorf("FormatMemory(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// The host's own facts name its processors, and its memory where the system shows it.
func TestHostReadsTheMachine(t *testing.T) {
	got := size.Host()

	// Require the processors the runtime counts and memory of zero or more
	if got.CPUs != runtime.NumCPU() || got.Memory < 0 {
		t.Errorf("Host() = %+v, want %d processors and memory of zero or more", got, runtime.NumCPU())
	}
}

// Settings beyond what the host offers name the VM's own setting and what the host offers.
func TestVMNamesItsSettingBeyondTheHost(t *testing.T) {
	host := size.Machine{CPUs: 4, Memory: 8 * gib}
	sets := map[string]size.Settings{
		"vm.cpus asks for 5 processors, where this machine offers 4: ": {CPUs: 5},
		"vm.memory asks for 9GiB, where this machine offers 8GiB: ":    {Memory: 9 * gib},
	}
	// Size the VM with each setting beyond the host
	for want, set := range sets {
		_, err := size.VM(host, set, size.Settings{})

		// Require the message that names the VM's setting
		if err == nil || err.Error() != want+size.ErrTooLarge.Error() {
			t.Errorf("VM(%+v) = %v, want %s%v", set, err, want, size.ErrTooLarge)
		}
	}
}

// A host whose memory stays unknown points at the VM's own memory setting.
func TestVMAsksForTheVMsOwnMemory(t *testing.T) {
	_, err := size.VM(size.Machine{CPUs: 4}, size.Settings{}, size.Settings{})

	// Require the VM's setting named
	if err == nil || !strings.Contains(err.Error(), `"vm": {"memory": "8GiB"}`) {
		t.Errorf("VM() = %v, want the VM's memory setting named", err)
	}
}

// Memory below what a VM takes to boot is turned away, naming the least a VM takes.
func TestVMTurnsAwayMemoryBelowWhatAVMTakes(t *testing.T) {
	host := size.Machine{CPUs: 16, Memory: 32 * gib}

	_, err := size.VM(host, size.Settings{Memory: 512 << 20}, size.Settings{})

	want := "vm.memory asks for 512MiB, where a VM takes at least 1GiB"
	// Require the setting turned away with the least a VM takes
	if !errors.Is(err, size.ErrTooSmall) || !strings.HasPrefix(err.Error(), want) {
		t.Errorf("VM() = %v, want %q and %v", err, want, size.ErrTooSmall)
	}
}

// The cage's resources fit within the VM's size, each part compared where the home sets both.
func TestTheCagesResourcesFitTheVM(t *testing.T) {
	cases := map[string]struct {
		vm, cage size.Settings
		want     string
	}{
		"processors beyond the VM's": {size.Settings{CPUs: 2}, size.Settings{CPUs: 4}, "resources.cpus asks for 4 processors, where the home's VM offers 2: "},
		"memory beyond the VM's":     {size.Settings{Memory: 4 * gib}, size.Settings{Memory: 8 * gib}, "resources.memory asks for 8GiB, where the home's VM offers 4GiB: "},
		"processors the VM leaves":   {size.Settings{Memory: 4 * gib}, size.Settings{CPUs: 64}, ""},
		"memory the VM leaves":       {size.Settings{CPUs: 2}, size.Settings{Memory: 64 * gib}, ""},
		"both within":                {size.Settings{CPUs: 4, Memory: 8 * gib}, size.Settings{CPUs: 2, Memory: 2 * gib}, ""},
	}
	// Compare the cage's resources with each VM size
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			err := size.Fits(c.vm, c.cage)

			// Require the part beyond the VM named, and nothing where each part fits or stays unset
			if c.want == "" && err != nil || c.want != "" && (err == nil || err.Error() != c.want+size.ErrTooLarge.Error()) {
				t.Errorf("Fits(%+v, %+v) = %v, want %q", c.vm, c.cage, err, c.want)
			}
		})
	}
}

//go:build cgo

package vm

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"os"
	"strings"

	"github.com/Code-Hex/vz/v4"
)

// errNotAsked marks a guest that is yet to take a request to power off.
var errNotAsked = errors.New("the guest is yet to take a request to power off")

// vzMachine is a VM the framework runs in this process, with the one vsock device it has.
type vzMachine struct {
	machine  *vz.VirtualMachine
	socket   *vz.VirtioSocketDevice
	failures chan error
	stopped  chan error
}

// boot starts a VM in the framework from a spec, on EFI with its disks, its console's log, an entropy source, a memory
// balloon and a vsock device as its one link to the host, and watches it until it stops, noting the start and each
// state the VM moves to on the trail.
func boot(s vzSpec, trail *log.Logger) (vzVM, error) {
	config, err := vzConfig(s)
	// Hand back a VM the framework refuses to lay out
	if err != nil {
		return nil, err
	}
	machine, err := vz.NewVirtualMachine(config)
	// Hand back a VM the framework fails to make
	if err != nil {
		return nil, err
	}
	m := &vzMachine{machine: machine, failures: make(chan error, 1), stopped: make(chan error, 1)}
	changed := make(chan vz.VirtualMachineState, 1)
	unwatch, err := machine.StateChangedNotify(changed)
	// Hand back a VM whose state stays out of sight
	if err != nil {
		return nil, err
	}
	unfail, err := machine.DidStopWithErrorNotify(m.failures)
	// Hand back a VM whose failures stay out of sight
	if err != nil {
		unwatch()
		return nil, err
	}
	trail.Print("start the VM")
	// Hand back a VM that fails to start
	if err := machine.Start(); err != nil {
		unwatch()
		unfail()
		return nil, err
	}
	sockets := machine.SocketDevices()
	// Hand back a VM that lacks its vsock device
	if len(sockets) != 1 {
		unwatch()
		unfail()
		return nil, fmt.Errorf("the VM has %d vsock devices, want one", len(sockets))
	}
	m.socket = sockets[0]
	go m.watch(changed, trail, func() {
		unwatch()
		unfail()
	})
	return m, nil
}

// watch follows the VM's state until it stops, noting each state it moves to, and hands its end over: empty where it
// stopped and the framework's words where it failed.
func (m *vzMachine) watch(changed <-chan vz.VirtualMachineState, trail *log.Logger, unwatch func()) {
	defer unwatch()
	last := vz.VirtualMachineState(-1)
	// Look at the state at each change until the VM stops
	for {
		state := m.machine.State()
		// Note each state the VM moves to
		if state != last {
			trail.Printf("the VM's state is %s", strings.ToLower(strings.TrimPrefix(state.String(), "VirtualMachineState")))
			last = state
		}
		// Hand over the end of a VM that stopped
		if state == vz.VirtualMachineStateStopped {
			m.stopped <- nil
			return
		}
		// Hand over the framework's words for a VM that failed
		if state == vz.VirtualMachineStateError {
			m.stopped <- m.failure()
			return
		}
		<-changed
	}
}

// failure names why the VM stopped with an error, in the framework's words where it gave any.
func (m *vzMachine) failure() error {
	// Take the framework's words where they arrived
	select {
	case err := <-m.failures:
		return fmt.Errorf("the VM stopped with an error: %w", err)
	default:
		return errors.New("the VM stopped with an error")
	}
}

// vzConfig lays a spec out as the framework's configuration and validates it.
func vzConfig(s vzSpec) (*vz.VirtualMachineConfiguration, error) {
	loader, err := efiLoader(s.EFIVars)
	// Hand back a boot loader that fails to appear
	if err != nil {
		return nil, err
	}
	config, err := vz.NewVirtualMachineConfiguration(loader, s.CPUs, s.Memory)
	// Hand back processors and memory the framework refuses
	if err != nil {
		return nil, err
	}
	platform, err := genericPlatform(s.MachineID)
	// Hand back a platform that fails to appear
	if err != nil {
		return nil, err
	}
	config.SetPlatformVirtualMachineConfiguration(platform)
	disks, err := vzDisks(s.Disks)
	// Hand back disks the framework refuses
	if err != nil {
		return nil, err
	}
	config.SetStorageDevicesVirtualMachineConfiguration(disks)
	console, err := vzConsole(s.Serial)
	// Hand back a console that fails to appear
	if err != nil {
		return nil, err
	}
	config.SetSerialPortsVirtualMachineConfiguration([]*vz.VirtioConsoleDeviceSerialPortConfiguration{console})
	// Hand back devices the framework refuses
	if err := vzDevices(config); err != nil {
		return nil, err
	}
	valid, err := config.Validate()
	// Hand back a configuration the framework turns away
	if !valid || err != nil {
		return nil, fmt.Errorf("the framework turns the VM away: %w", err)
	}
	return config, nil
}

// efiLoader is the EFI boot loader with the VM's variable store, made at the VM's first boot.
func efiLoader(path string) (*vz.EFIBootLoader, error) {
	var opts []vz.NewEFIVariableStoreOption
	_, err := os.Stat(path)
	// Make the store at the first boot
	if errors.Is(err, fs.ErrNotExist) {
		opts = append(opts, vz.WithCreatingEFIVariableStore())
	}
	store, err := vz.NewEFIVariableStore(path, opts...)
	// Hand back a store that fails to open
	if err != nil {
		return nil, err
	}
	return vz.NewEFIBootLoader(vz.WithEFIVariableStore(store))
}

// genericPlatform is the platform of a Linux guest, with the machine identifier the VM keeps from its first boot.
func genericPlatform(path string) (*vz.GenericPlatformConfiguration, error) {
	id, err := machineIdentifier(path)
	// Hand back an identifier that fails to appear
	if err != nil {
		return nil, err
	}
	return vz.NewGenericPlatformConfiguration(vz.WithGenericMachineIdentifier(id))
}

// machineIdentifier reads the VM's machine identifier, made and kept at the VM's first boot.
func machineIdentifier(path string) (*vz.GenericMachineIdentifier, error) {
	_, err := os.Stat(path)
	// Read the identifier the VM keeps
	if err == nil {
		return vz.NewGenericMachineIdentifierWithDataPath(path)
	}
	id, err := vz.NewGenericMachineIdentifier()
	// Hand back an identifier that fails to appear
	if err != nil {
		return nil, err
	}
	return id, os.WriteFile(path, id.DataRepresentation(), 0o600)
}

// vzDisks lays each disk out as a virtio block device, its cache kept on the host.
func vzDisks(disks []vzDisk) ([]vz.StorageDeviceConfiguration, error) {
	var devices []vz.StorageDeviceConfiguration
	// Lay out each disk in turn
	for _, d := range disks {
		attachment, err := vz.NewDiskImageStorageDeviceAttachmentWithCacheAndSync(d.Path, d.ReadOnly, vz.DiskImageCachingModeCached, vz.DiskImageSynchronizationModeFsync)
		// Hand back a disk that fails to attach
		if err != nil {
			return nil, err
		}
		device, err := vz.NewVirtioBlockDeviceConfiguration(attachment)
		// Hand back a device that fails to appear
		if err != nil {
			return nil, err
		}
		// Name the disk to the guest where it has a name
		if d.ID != "" {
			// Hand back a name the framework refuses
			if err := device.SetBlockDeviceIdentifier(d.ID); err != nil {
				return nil, err
			}
		}
		devices = append(devices, device)
	}
	return devices, nil
}

// vzConsole is the VM's console, written to its log.
func vzConsole(path string) (*vz.VirtioConsoleDeviceSerialPortConfiguration, error) {
	attachment, err := vz.NewFileSerialPortAttachment(path, false)
	// Hand back a log that fails to open
	if err != nil {
		return nil, err
	}
	return vz.NewVirtioConsoleDeviceSerialPortConfiguration(attachment)
}

// vzDevices gives the VM the devices every VM has: an entropy source, a memory balloon and its vsock device.
func vzDevices(config *vz.VirtualMachineConfiguration) error {
	entropy, err := vz.NewVirtioEntropyDeviceConfiguration()
	// Hand back an entropy source that fails to appear
	if err != nil {
		return err
	}
	config.SetEntropyDevicesVirtualMachineConfiguration([]*vz.VirtioEntropyDeviceConfiguration{entropy})
	balloon, err := vz.NewVirtioTraditionalMemoryBalloonDeviceConfiguration()
	// Hand back a balloon that fails to appear
	if err != nil {
		return err
	}
	config.SetMemoryBalloonDevicesVirtualMachineConfiguration([]vz.MemoryBalloonDeviceConfiguration{balloon})
	socket, err := vz.NewVirtioSocketDeviceConfiguration()
	// Hand back a vsock device that fails to appear
	if err != nil {
		return err
	}
	config.SetSocketDevicesVirtualMachineConfiguration([]vz.SocketDeviceConfiguration{socket})
	return nil
}

// Listen takes the guest's connections to a port on the host.
func (m *vzMachine) Listen(port uint32) (net.Listener, error) {
	l, err := m.socket.Listen(port)
	// Hand back a port the device refuses as a bare failure
	if err != nil {
		return nil, err
	}
	return l, nil
}

// Connect opens a connection to a port the guest serves.
func (m *vzMachine) Connect(ctx context.Context, port uint32) (net.Conn, error) {
	c, err := m.socket.ConnectContext(ctx, port)
	// Hand back a port the guest leaves unserved as a bare failure
	if err != nil {
		return nil, err
	}
	return c, nil
}

// RequestStop asks the guest to power off, as the power button does.
func (m *vzMachine) RequestStop() error {
	// Name a guest that is yet to take requests
	if !m.machine.CanRequestStop() {
		return errNotAsked
	}
	asked, err := m.machine.RequestStop()
	// Name a guest that is yet to take the request
	if err == nil && !asked {
		return errNotAsked
	}
	return err
}

// Stop ends the VM through the framework at once.
func (m *vzMachine) Stop() error {
	return m.machine.Stop()
}

// Stopped hands over the VM's end once it stops.
func (m *vzMachine) Stopped() <-chan error {
	return m.stopped
}

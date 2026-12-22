package vm

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// The files of a VM that runs under HCS, in the VM's folder.
const (
	rootDisk = "root.vhdx"
	dataDisk = "data.vhdx"
	seedISO  = "seed.iso"
)

// The SCSI controllers of a VM under HCS, named by the GUIDs hcsshim gives its first two, which the guest reads as the
// controllers' bus IDs. The data disk sits alone on the second, where the guest's udev rule finds it.
const (
	bootController = "df6d0690-79e5-55b6-a5ec-c1e2f77f580a"
	dataController = "0110f83b-de10-5172-a266-78bca56bf50a"
)

// computeConfig is what a VM's compute system document is made from.
type computeConfig struct {
	// Machine is the VM's processors, memory and name.
	Machine Machine
	// Folder is the folder that holds the VM's files.
	Folder string
	// ID is the compute system's ID.
	ID string
	// User is the security identifier of the user the VM belongs to.
	User string
}

// The parts of an HCS compute system document that a VM of a home uses, at schema 2.5.
type (
	computeDocument struct {
		Owner                             string         `json:"Owner"`
		SchemaVersion                     schemaVersion  `json:"SchemaVersion"`
		ShouldTerminateOnLastHandleClosed bool           `json:"ShouldTerminateOnLastHandleClosed"`
		VirtualMachine                    virtualMachine `json:"VirtualMachine"`
	}
	schemaVersion struct {
		Major int `json:"Major"`
		Minor int `json:"Minor"`
	}
	virtualMachine struct {
		Chipset         chipset         `json:"Chipset"`
		ComputeTopology computeTopology `json:"ComputeTopology"`
		Devices         devices         `json:"Devices"`
		Services        services        `json:"Services"`
	}
	chipset struct {
		Uefi uefi `json:"Uefi"`
	}
	uefi struct {
		BootThis bootEntry `json:"BootThis"`
		Console  string    `json:"Console"`
	}
	bootEntry struct {
		DeviceType string `json:"DeviceType"`
		DevicePath string `json:"DevicePath"`
		DiskNumber int    `json:"DiskNumber"`
	}
	computeTopology struct {
		Memory    memory    `json:"Memory"`
		Processor processor `json:"Processor"`
	}
	memory struct {
		Backing  string `json:"Backing"`
		SizeInMB int64  `json:"SizeInMB"`
	}
	processor struct {
		Count int `json:"Count"`
	}
	devices struct {
		ComPorts map[string]comPort `json:"ComPorts"`
		HvSocket hvSocket           `json:"HvSocket"`
		Scsi     map[string]scsi    `json:"Scsi"`
	}
	comPort struct {
		NamedPipe string `json:"NamedPipe"`
	}
	hvSocket struct {
		HvSocketConfig hvSocketConfig `json:"HvSocketConfig"`
	}
	hvSocketConfig struct {
		DefaultBindSecurityDescriptor    string `json:"DefaultBindSecurityDescriptor"`
		DefaultConnectSecurityDescriptor string `json:"DefaultConnectSecurityDescriptor"`
	}
	scsi struct {
		Attachments map[string]attachment `json:"Attachments"`
	}
	attachment struct {
		Path     string `json:"Path"`
		ReadOnly bool   `json:"ReadOnly,omitempty"`
		Type     string `json:"Type"`
	}
	services struct {
		Heartbeat struct{} `json:"Heartbeat"`
		Shutdown  struct{} `json:"Shutdown"`
		Timesync  struct{} `json:"Timesync"`
	}
)

// computeSystem writes the document HCS makes a VM's compute system from: UEFI boot from the VM's disk, its seed
// beside it, the data disk on a controller of its own, the console on a pipe, Hyper-V sockets open to the system and
// the VM's user alone, and the shutdown, heartbeat and time sync services, the last of which gives the guest the
// hypervisor's clock. The VM keeps running once its maker ends, and holds no network adapter.
func computeSystem(c computeConfig) (string, error) {
	access := "D:P(A;;FA;;;SY)(A;;FA;;;" + c.User + ")"
	doc := computeDocument{
		Owner:         "o3s",
		SchemaVersion: schemaVersion{Major: 2, Minor: 5},
		VirtualMachine: virtualMachine{
			Chipset: chipset{Uefi: uefi{
				BootThis: bootEntry{DeviceType: "ScsiDrive", DevicePath: bootController, DiskNumber: 0},
				Console:  "ComPort1",
			}},
			ComputeTopology: computeTopology{
				Memory:    memory{Backing: "Virtual", SizeInMB: c.Machine.Memory >> 20},
				Processor: processor{Count: c.Machine.CPUs},
			},
			Devices: devices{
				ComPorts: map[string]comPort{"0": {NamedPipe: serialPipe(c.ID)}},
				HvSocket: hvSocket{HvSocketConfig: hvSocketConfig{DefaultBindSecurityDescriptor: access, DefaultConnectSecurityDescriptor: access}},
				Scsi: map[string]scsi{
					bootController: {Attachments: map[string]attachment{
						"0": {Path: windowsPath(c.Folder, rootDisk), Type: "VirtualDisk"},
						"1": {Path: windowsPath(c.Folder, seedISO), ReadOnly: true, Type: "Iso"},
					}},
					dataController: {Attachments: map[string]attachment{
						"0": {Path: windowsPath(c.Folder, dataDisk), Type: "VirtualDisk"},
					}},
				},
			},
		},
	}
	b, err := json.MarshalIndent(doc, "", "  ")
	return string(b), err
}

// systemID is the ID of a VM's compute system, which HCS keeps for every user of the machine: the VM's name, followed
// by a digest of the folder that holds its files, so the VMs of one name in other folders keep apart.
func systemID(name, folder string) string {
	sum := sha256.Sum256([]byte(folder))
	return name + "-" + hex.EncodeToString(sum[:4])
}

// serialPipe is the pipe the VM's console writes to.
func serialPipe(id string) string {
	return `\\.\pipe\` + id + "-com1"
}

// windowsPath names a file in a folder on Windows.
func windowsPath(folder, file string) string {
	return folder + `\` + file
}

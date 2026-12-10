//go:build windows

package vm

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"

	"github.com/Microsoft/go-winio/vhd"
	"golang.org/x/sys/windows"
)

// The calls of the virtual disk service that read and grow a disk, in virtdisk.dll.
var (
	virtdisk                      = windows.NewLazySystemDLL("virtdisk.dll")
	procGetVirtualDiskInformation = virtdisk.NewProc("GetVirtualDiskInformation")
	procResizeVirtualDisk         = virtdisk.NewProc("ResizeVirtualDisk")
)

// getVirtualDiskInfoSize asks GetVirtualDiskInformation for the disk's sizes.
const getVirtualDiskInfoSize = 1

// virtualDiskSizeInfo is GET_VIRTUAL_DISK_INFO with its sizes.
type virtualDiskSizeInfo struct {
	version      uint32
	_            uint32
	virtualSize  uint64
	physicalSize uint64
	blockSize    uint32
	sectorSize   uint32
}

// resizeParameters is RESIZE_VIRTUAL_DISK_PARAMETERS at its first version.
type resizeParameters struct {
	version uint32
	_       uint32
	newSize uint64
}

// growVHDX grows a VHDX disk while no VM holds it to the size asked for, rounded up to whole sectors, a larger disk
// keeping its own, since a smaller size would cut off the data at its end.
func growVHDX(disk string, size int64) (err error) {
	h, err := vhd.OpenVirtualDisk(disk, vhd.VirtualDiskAccessNone, vhd.OpenVirtualDiskFlagNone)
	// Hand back a disk out of reach
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, syscall.CloseHandle(h)) }()
	info := virtualDiskSizeInfo{version: getVirtualDiskInfoSize}
	infoSize := uint32(unsafe.Sizeof(info))
	r, _, _ := procGetVirtualDiskInformation.Call(uintptr(h), uintptr(unsafe.Pointer(&infoSize)), uintptr(unsafe.Pointer(&info)), 0)
	// Hand back a disk whose size stays unknown, the call's code in the lower half of its register
	if code := lowerHalf(r); code != 0 {
		return fmt.Errorf("read the size of %s: %w", disk, syscall.Errno(code))
	}
	want := uint64((size + sectorSize - 1) / sectorSize * sectorSize) //nolint:gosec // a disk's size is never negative
	// Keep a disk that holds the size already
	if want <= info.virtualSize {
		return nil
	}
	params := resizeParameters{version: 1, newSize: want}
	r, _, _ = procResizeVirtualDisk.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&params)), 0)
	// Hand back a disk that fails to grow, the call's code in the lower half of its register
	if code := lowerHalf(r); code != 0 {
		return fmt.Errorf("grow %s: %w", disk, syscall.Errno(code))
	}
	return nil
}

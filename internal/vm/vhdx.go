//go:build linux || windows

package vm

import (
	"io"
	"os"
	"strings"

	"github.com/klauspost/compress/zstd"
	"github.com/lima-vm/go-qcow2reader/image/vhdx"
)

// sectorSize is the unit a VHDX disk's size comes in.
const sectorSize = 512

// unpackVHDX decompresses a packed base image into a dynamic VHDX disk of the size asked for, every block of zeros
// left unallocated. The disk appears whole or stays absent.
func unpackVHDX(packed, disk string, size int64) error {
	src, err := os.Open(packed)
	// Hand back a packed base out of reach
	if err != nil {
		return err
	}
	defer src.Close()
	z, err := zstd.NewReader(src)
	// Hand back a base that fails to read as packed
	if err != nil {
		return err
	}
	defer z.Close()
	return writeVHDX(disk, size, z)
}

// newVHDX makes an empty dynamic VHDX disk of the size asked for, whose file holds no data until the guest writes.
// The disk appears whole or stays absent.
func newVHDX(disk string, size int64) error {
	return writeVHDX(disk, size, strings.NewReader(""))
}

// writeVHDX writes a dynamic VHDX disk of the size asked for, rounded up to whole sectors, holding what src reads from
// the disk's start. The disk appears whole or stays absent.
func writeVHDX(disk string, size int64, src io.Reader) error {
	return replace(disk, func(f *os.File) error {
		w, err := vhdx.NewWriter(f, (size+sectorSize-1)/sectorSize*sectorSize, vhdx.WriterOptions{})
		// Hand back a size the format refuses
		if err != nil {
			return err
		}
		// Hand back an image that fails to copy or outgrows the disk
		if _, err := io.Copy(io.NewOffsetWriter(w, 0), src); err != nil {
			return err
		}
		return w.Close()
	})
}

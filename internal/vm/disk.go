//go:build linux || darwin

package vm

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/klauspost/compress/zstd"
)

// holeBlock is the span a sparse copy looks at, a filesystem block, each span of zeros alone left as a hole.
const holeBlock = 4096

// copyChunk is how much a sparse copy reads at once.
const copyChunk = 1 << 20

// cloneDisk makes a home's disk from the base, sharing the base's blocks where the filesystem lets two files share
// them and copying it with its holes otherwise, then grows it to the size asked for. The disk appears whole or stays
// absent.
func cloneDisk(base, disk string, size int64) error {
	clone := filepath.Join(filepath.Dir(disk), "."+filepath.Base(disk)+".clone")
	_ = os.Remove(clone)
	defer os.Remove(clone)
	// Copy the base where the filesystem keeps every file's blocks apart
	if cloneFile(base, clone) != nil {
		return copyDisk(base, disk, size)
	}
	// Hand back a clone that fails to grow
	if err := growDisk(clone, size); err != nil {
		return err
	}
	return os.Rename(clone, disk)
}

// copyDisk makes a home's disk as a copy of the base with its holes, grown to the size asked for. The disk appears
// whole or stays absent.
func copyDisk(base, disk string, size int64) error {
	src, err := os.Open(base)
	// Hand back a base out of reach
	if err != nil {
		return err
	}
	defer src.Close()
	return replace(disk, func(dst *os.File) error {
		// Hand back a copy that fails part way
		if err := copySparse(dst, src); err != nil {
			return err
		}
		return grow(dst, size)
	})
}

// newDataDisk makes an empty disk of the size asked for, a sparse file that holds no blocks until the guest writes. The
// disk appears whole or stays absent.
func newDataDisk(disk string, size int64) error {
	return replace(disk, func(dst *os.File) error { return grow(dst, size) })
}

// growDisk grows a disk to the size asked for, its data kept in place.
func growDisk(disk string, size int64) error {
	f, err := os.OpenFile(disk, os.O_WRONLY, 0)
	// Hand back a disk out of reach
	if err != nil {
		return err
	}
	return errors.Join(grow(f, size), f.Close())
}

// grow extends a disk's file to the size asked for, a larger disk keeping its own, since a smaller size would cut off
// the data at its end.
func grow(f *os.File, size int64) error {
	info, err := f.Stat()
	// Hand back a disk whose size stays unknown
	if err != nil {
		return err
	}
	// Grow the disk where it falls short of the size
	if size > info.Size() {
		return f.Truncate(size)
	}
	return nil
}

// unpack decompresses a packed base to a raw disk, every run of zeros left as a hole. The disk appears whole or stays
// absent.
func unpack(packed, raw string) error {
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
	return replace(raw, func(dst *os.File) error { return copySparse(dst, z) })
}

// replace writes a file beside its place with the function given and moves it into place once the function succeeds.
func replace(path string, write func(*os.File) error) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	// Hand back a folder that refuses a new file
	if err != nil {
		return err
	}
	// Clean up the temporary file whenever it stays behind
	defer os.Remove(tmp.Name())
	// Hand back a write that fails
	if err := write(tmp); err != nil {
		return errors.Join(err, tmp.Close())
	}
	// Hand back a file that fails to close
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// copySparse copies src to dst, writing each run of blocks that hold data and passing over each block of zeros, so
// those stay holes, and sets dst's length to the bytes copied.
func copySparse(dst *os.File, src io.Reader) error {
	buf := make([]byte, copyChunk)
	zeros := make([]byte, holeBlock)
	var off int64
	// Copy chunk by chunk until the source ends
	for {
		n, err := io.ReadFull(src, buf)
		// Write the chunk's runs of data
		if werr := writeData(dst, buf[:n], zeros, off); werr != nil {
			return werr
		}
		off += int64(n)
		// Finish at the source's end
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return dst.Truncate(off)
		}
		// Hand back a source that breaks off
		if err != nil {
			return err
		}
	}
}

// writeData writes every run of blocks in a chunk that holds data at its place in dst, the chunk starting at off.
func writeData(dst *os.File, chunk, zeros []byte, off int64) error {
	start := -1
	// Look at the chunk block by block, writing each run of data where a block of zeros ends it
	for i := 0; i < len(chunk); i += holeBlock {
		end := min(i+holeBlock, len(chunk))
		data := !bytes.Equal(chunk[i:end], zeros[:end-i])
		// Open a run at a block that holds data
		if data && start < 0 {
			start = i
		}
		// Write the run a block of zeros ends
		if !data && start >= 0 {
			// Hand back a write that fails
			if _, err := dst.WriteAt(chunk[start:i], off+int64(start)); err != nil {
				return err
			}
			start = -1
		}
	}
	// Write the run the chunk's end closes
	if start >= 0 {
		_, err := dst.WriteAt(chunk[start:], off+int64(start))
		return err
	}
	return nil
}

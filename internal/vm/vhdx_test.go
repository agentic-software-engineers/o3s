//go:build linux || windows

package vm

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// vhdxSignature opens every VHDX file.
const vhdxSignature = "vhdxfile"

// aPackedImage writes a packed disk image with data at both ends and zeros between, as the base image holds.
func aPackedImage(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "base.raw.zst")
	var packed bytes.Buffer
	z, _ := zstd.NewWriter(&packed)
	_, _ = z.Write([]byte(fixture.Message))
	_, _ = z.Write(make([]byte, 1<<22))
	_, _ = z.Write([]byte(fixture.Reply))
	_ = z.Close()
	// Stop when the image fails to keep
	if err := os.WriteFile(path, packed.Bytes(), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return path
}

// vhdxFile reads the first bytes of a disk and its size.
func vhdxFile(t *testing.T, path string) (string, int64) {
	t.Helper()
	f, err := os.Open(path)
	// Stop when the disk fails to open
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close()
	b := make([]byte, len(vhdxSignature))
	_, _ = io.ReadFull(f, b)
	info, _ := f.Stat()
	return string(b), info.Size()
}

// A packed base image becomes a VHDX disk of the size asked for, whose file holds the image's data alone.
func TestUnpackVHDXWritesTheImageAsADynamicDisk(t *testing.T) {
	packed := aPackedImage(t)
	disk := filepath.Join(t.TempDir(), rootDisk)

	err := unpackVHDX(packed, disk, fixture.VMDisk)

	signature, size := vhdxFile(t, disk)
	// Require a VHDX file far smaller than the disk it holds
	if err != nil || signature != vhdxSignature || size > fixture.VMDisk>>10 {
		t.Errorf("unpackVHDX() = %v, file starts %q at %d bytes, want %q below %d bytes", err, signature, size, vhdxSignature, int64(fixture.VMDisk>>10))
	}
}

// An empty data disk is a VHDX disk of the size asked for whose file holds no data yet.
func TestNewVHDXWritesAnEmptyDynamicDisk(t *testing.T) {
	disk := filepath.Join(t.TempDir(), dataDisk)

	err := newVHDX(disk, fixture.VMData)

	signature, size := vhdxFile(t, disk)
	// Require a VHDX file far smaller than the disk it holds
	if err != nil || signature != vhdxSignature || size > fixture.VMData>>10 {
		t.Errorf("newVHDX() = %v, file starts %q at %d bytes, want %q below %d bytes", err, signature, size, vhdxSignature, int64(fixture.VMData>>10))
	}
}

// A packed image larger than the disk asked for is turned away, the disk left absent.
func TestUnpackVHDXTurnsAwayAnImageLargerThanTheDisk(t *testing.T) {
	packed := aPackedImage(t)
	disk := filepath.Join(t.TempDir(), rootDisk)

	err := unpackVHDX(packed, disk, 1<<20)

	_, statErr := os.Stat(disk)
	// Require a failure and no disk
	if err == nil || !os.IsNotExist(statErr) {
		t.Errorf("unpackVHDX() = %v, disk %v, want a failure and no disk", err, statErr)
	}
}

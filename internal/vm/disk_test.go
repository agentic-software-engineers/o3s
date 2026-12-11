//go:build linux || darwin

package vm

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// holeSize is the length of the hole a test disk holds between its data.
const holeSize = 1 << 22

// aSparseDisk writes a disk with data at both ends and a hole between, and hands back its content.
func aSparseDisk(t *testing.T, path string) []byte {
	t.Helper()
	content := append(append([]byte(fixture.Message), make([]byte, holeSize)...), fixture.Reply...)
	f, err := os.Create(path)
	// Stop when the disk fails to appear
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	defer f.Close()
	_, _ = f.WriteAt([]byte(fixture.Message), 0)
	_, _ = f.WriteAt([]byte(fixture.Reply), int64(len(fixture.Message)+holeSize))
	return content
}

// allocated is how many bytes of a file the filesystem holds on disk.
func allocated(t *testing.T, path string) int64 {
	t.Helper()
	info, err := os.Stat(path)
	// Stop when the file fails to show
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	return info.Sys().(*syscall.Stat_t).Blocks * 512
}

// head reads the first bytes of a file and its size.
func head(t *testing.T, path string, n int) ([]byte, int64) {
	t.Helper()
	f, err := os.Open(path)
	// Stop when the file fails to open
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close()
	b := make([]byte, n)
	_, _ = io.ReadFull(f, b)
	info, _ := f.Stat()
	return b, info.Size()
}

// A home's disk copies the base whole, its holes kept, grown to the size the home asks for.
func TestCloneDiskKeepsHolesAndGrows(t *testing.T) {
	dir := t.TempDir()
	base, disk := filepath.Join(dir, "base"), filepath.Join(dir, diskFile)
	content := aSparseDisk(t, base)

	err := cloneDisk(base, disk, fixture.VMDisk)

	got, size := head(t, disk, len(content))
	// Require the base's bytes at the start of a disk of the size asked for
	if err != nil || size != fixture.VMDisk || !bytes.Equal(got, content) {
		t.Errorf("cloneDisk() = %v, size %d, want %d starting with the base", err, size, int64(fixture.VMDisk))
	}
	// Require the hole kept
	if a := allocated(t, disk); a >= holeSize {
		t.Errorf("cloneDisk() allocated %d bytes, want below the hole's %d", a, holeSize)
	}
}

// A disk larger than the size asked for keeps its own size.
func TestCloneDiskKeepsALargerBase(t *testing.T) {
	dir := t.TempDir()
	base, disk := filepath.Join(dir, "base"), filepath.Join(dir, diskFile)
	content := aSparseDisk(t, base)

	err := cloneDisk(base, disk, 0)

	got, _ := os.ReadFile(disk)
	// Require the base's bytes alone
	if err != nil || !bytes.Equal(got, content) {
		t.Errorf("cloneDisk() = %v, size %d, want the base's %d", err, len(got), len(content))
	}
}

// A compressed base unpacks to its bytes, its runs of zeros turned into holes.
func TestUnpackKeepsHoles(t *testing.T) {
	dir := t.TempDir()
	packed, raw := filepath.Join(dir, "base.zst"), filepath.Join(dir, "base")
	content := aSparseDisk(t, raw)
	f, _ := os.Create(packed)
	w, _ := zstd.NewWriter(f)
	_, _ = w.Write(content)
	_ = w.Close()
	_ = f.Close()

	err := unpack(packed, raw)

	got, _ := os.ReadFile(raw)
	// Require the bytes whole
	if err != nil || !bytes.Equal(got, content) {
		t.Errorf("unpack() = %v, size %d, want the %d bytes packed", err, len(got), len(content))
	}
	// Require the hole kept
	if a := allocated(t, raw); a >= holeSize {
		t.Errorf("unpack() allocated %d bytes, want below the hole's %d", a, holeSize)
	}
}

// A new data disk holds no blocks at the size asked for.
func TestNewDataDiskIsSparseAtItsSize(t *testing.T) {
	disk := filepath.Join(t.TempDir(), dataFile)

	err := newDataDisk(disk, fixture.VMData)

	_, size := head(t, disk, 0)
	// Require a disk of the size asked for that holds no blocks
	if a := allocated(t, disk); err != nil || size != fixture.VMData || a != 0 {
		t.Errorf("newDataDisk() = %v, size %d, allocated %d, want size %d with nothing allocated", err, size, a, int64(fixture.VMData))
	}
}

// A disk grows to a larger size asked for, its data kept.
func TestGrowDiskGrowsUpward(t *testing.T) {
	disk := filepath.Join(t.TempDir(), dataFile)
	content := aSparseDisk(t, disk)

	err := growDisk(disk, fixture.VMData)

	got, size := head(t, disk, len(content))
	// Require the data at the start of a disk of the size asked for
	if err != nil || size != fixture.VMData || !bytes.Equal(got, content) {
		t.Errorf("growDisk() = %v, size %d, want %d starting with the data", err, size, int64(fixture.VMData))
	}
}

// A disk larger than the size asked for keeps its size and its data, since a smaller size would cut its end off.
func TestGrowDiskKeepsALargerDisk(t *testing.T) {
	disk := filepath.Join(t.TempDir(), dataFile)
	content := aSparseDisk(t, disk)

	err := growDisk(disk, int64(len(fixture.Message)))

	got, _ := os.ReadFile(disk)
	// Require the disk whole
	if err != nil || !bytes.Equal(got, content) {
		t.Errorf("growDisk() = %v, size %d, want the disk's %d", err, len(got), len(content))
	}
}

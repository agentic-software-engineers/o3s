//go:build linux || darwin

package vm

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/klauspost/compress/zstd"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/report"
)

// aVM lays out the folder of a VM that exists, its disk in place, and hands back the folder.
func aVM(t *testing.T) string {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	dir := vmDir(fixture.VMName)
	// Stop when the VM's folder fails to appear
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	_ = os.WriteFile(filepath.Join(dir, diskFile), nil, 0o600)
	return dir
}

// A base image fetched the first time reports its steps: the download, its bytes counted, then the
// unpacking.
func TestTheBaseImageReportsItsDownloadAndUnpacking(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", filepath.Join(dir, "data"))
	image := filepath.Join(dir, "base.raw.zst")
	var packed bytes.Buffer
	w, _ := zstd.NewWriter(&packed)
	_, _ = w.Write([]byte(fixture.Message))
	_ = w.Close()
	sum := sha256.Sum256(packed.Bytes())
	// Stop where the image or its checksum stay unwritten
	if err := errors.Join(os.WriteFile(image, packed.Bytes(), 0o600), os.WriteFile(image+".sha256", []byte(hex.EncodeToString(sum[:])+"\n"), 0o600)); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Setenv(imageSetting, image)
	var events []report.Event
	r := report.New(func(e report.Event) { events = append(events, e) }, func() {})

	_, err := baseImage(report.WithReporter(t.Context(), r))

	var b report.Board
	// Take every event onto a board
	for _, e := range events {
		b = b.Apply(e)
	}
	rows := b.Rows()
	// Require the download counted whole, then the unpacking
	if err != nil || len(rows) != 2 || rows[0].Key != ImageStep.Key || rows[0].Count != int64(packed.Len()) || rows[1].Key != UnpackStep.Key {
		t.Errorf("baseImage() = %v, rows = %+v, want the download counted whole, then the unpacking", err, rows)
	}
}

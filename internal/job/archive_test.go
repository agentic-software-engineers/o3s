//go:build unix

package job_test

import (
	"archive/tar"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/job"
)

// read reads a file below a folder by its slash-separated path, empty where it is missing.
func read(t *testing.T, dir, name string) string {
	t.Helper()
	data, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
	return string(data)
}

// An image's files packed on one side unpack as the same files on the other, each in its folder.
func TestUnpackLaysOutThePackedFiles(t *testing.T) {
	files := map[string][]byte{fixture.PlanFile: []byte(fixture.PlanStep), fixture.EncryptedState: []byte(fixture.ApplyStep)}
	var archive bytes.Buffer
	// Stop when the files fail to pack
	if err := job.Pack(&archive, files); err != nil {
		t.Fatalf("Setup: Pack = %v", err)
	}
	dir := t.TempDir()

	err := job.Unpack(&archive, dir)

	// Require every file with its content
	if err != nil || read(t, dir, fixture.PlanFile) != fixture.PlanStep || read(t, dir, fixture.EncryptedState) != fixture.ApplyStep {
		t.Errorf("Unpack = %v, files %q and %q, want %q and %q", err, read(t, dir, fixture.PlanFile), read(t, dir, fixture.EncryptedState), fixture.PlanStep, fixture.ApplyStep)
	}
}

// A folder packed on one side unpacks with its folders, its files and their right to run.
func TestPackFolderCarriesFoldersFilesAndTheirRightToRun(t *testing.T) {
	src := t.TempDir()
	tool := filepath.Join(src, filepath.FromSlash(fixture.PlanFile))
	// Stop when the folder's files fail to appear
	if err := errors.Join(os.MkdirAll(filepath.Join(src, fixture.EmptyDir), 0o755), os.MkdirAll(filepath.Dir(tool), 0o755), os.WriteFile(tool, []byte(fixture.PlanStep), 0o755)); err != nil { //nolint:gosec // the test's file runs
		t.Fatalf("Setup: %v", err)
	}
	var archive bytes.Buffer
	// Stop when the folder fails to pack
	if err := job.PackFolder(&archive, src); err != nil {
		t.Fatalf("Setup: PackFolder = %v", err)
	}
	dir := t.TempDir()

	err := job.Unpack(&archive, dir)

	info, statErr := os.Stat(filepath.Join(dir, filepath.FromSlash(fixture.PlanFile)))
	_, emptyErr := os.Stat(filepath.Join(dir, fixture.EmptyDir))
	// Require the file with its content and its right to run, and the empty folder
	if err != nil || statErr != nil || emptyErr != nil || read(t, dir, fixture.PlanFile) != fixture.PlanStep || info.Mode().Perm()&0o100 == 0 {
		t.Errorf("Unpack = %v, file %v, folder %v, want the file runnable and the empty folder", err, statErr, emptyErr)
	}
}

// A folder that holds a link stays unpacked, since a link might lead anywhere on the host.
func TestPackFolderTurnsAwayALink(t *testing.T) {
	src := t.TempDir()
	// Stop when the link fails to appear
	if err := os.Symlink("/", filepath.Join(src, fixture.Job)); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	err := job.PackFolder(&bytes.Buffer{}, src)

	// Require the link turned away
	if !errors.Is(err, job.ErrEntry) {
		t.Errorf("PackFolder = %v, want ErrEntry", err)
	}
}

// An archive whose entry leaves its folder, or is a link, lands nothing.
func TestUnpackTurnsAwayAnEntryOutsideItsFolder(t *testing.T) {
	cases := map[string]*tar.Header{
		"leaving": {Name: fixture.EscapingPath, Typeflag: tar.TypeReg, Mode: 0o644},
		"link":    {Name: fixture.Job, Typeflag: tar.TypeSymlink, Linkname: "/", Mode: 0o777},
	}
	// Check each entry on its own
	for name, h := range cases {
		t.Run(name, func(t *testing.T) {
			var archive bytes.Buffer
			tw := tar.NewWriter(&archive)
			_ = tw.WriteHeader(h)
			_ = tw.Close()
			dir := t.TempDir()

			err := job.Unpack(&archive, dir)

			// Require the entry turned away
			if !errors.Is(err, job.ErrEntry) {
				t.Errorf("Unpack = %v, want ErrEntry", err)
			}
		})
	}
}

// The image a guest reads from an archive holds the packed files under the tag given.
func TestReadImageTakesThePackedFiles(t *testing.T) {
	files := map[string][]byte{fixture.PlanFile: []byte(fixture.PlanStep)}
	var archive bytes.Buffer
	// Stop when the files fail to pack
	if err := job.Pack(&archive, files); err != nil {
		t.Fatalf("Setup: Pack = %v", err)
	}

	img, err := job.ReadImage(&archive, fixture.Job)

	// Require the tag and the file
	if err != nil || img.Tag != fixture.Job || string(img.Files[fixture.PlanFile]) != fixture.PlanStep || len(img.Files) != 1 {
		t.Errorf("ReadImage = %+v, %v, want %s with %s", img, err, fixture.Job, fixture.PlanFile)
	}
}

// A shared folder lands in the guest under its name, in place of the folder shared under that name before.
func TestReceiveReplacesTheEarlierShare(t *testing.T) {
	root := t.TempDir()
	first, second := map[string][]byte{fixture.PlanFile: []byte(fixture.PlanStep)}, map[string][]byte{fixture.EncryptedState: []byte(fixture.ApplyStep)}
	var a, b bytes.Buffer
	// Stop when the files fail to pack
	if err := errors.Join(job.Pack(&a, first), job.Pack(&b, second)); err != nil {
		t.Fatalf("Setup: Pack = %v", err)
	}
	// Stop when the first share fails to land
	if _, err := job.Receive(&a, root, fixture.Job); err != nil {
		t.Fatalf("Setup: Receive = %v", err)
	}

	dir, err := job.Receive(&b, root, fixture.Job)

	entries, _ := os.ReadDir(root)
	// Require the second share alone, under the name, and nothing else beside it
	if err != nil || dir != filepath.Join(root, fixture.Job) || read(t, dir, fixture.EncryptedState) != fixture.ApplyStep || read(t, dir, fixture.PlanFile) != "" || len(entries) != 1 {
		t.Errorf("Receive = %q, %v, %d entries, want %s holding %s alone", dir, err, len(entries), fixture.Job, fixture.EncryptedState)
	}
}

// A share whose name leaves its folder lands nothing.
func TestReceiveTurnsAwayANameOutsideItsFolder(t *testing.T) {
	var archive bytes.Buffer
	_ = job.Pack(&archive, nil)

	_, err := job.Receive(&archive, t.TempDir(), fixture.EscapingPath)

	// Require the name turned away
	if !errors.Is(err, job.ErrEntry) {
		t.Errorf("Receive = %v, want ErrEntry", err)
	}
}

package cagelogs_test

import (
	"archive/tar"
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/cagelogs"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// fakeDocker stands in for the container engine with a stack of two containers, the second made an hour after the
// first, and records every call.
const fakeDocker = `#!/bin/sh
echo "$*" >> "$CALLS"
# Answer each question the way an engine with the stack would
case "$*" in
  info) echo engine ;;
  ps*) printf 'first\nsecond\n' ;;
  inspect\ --format*) printf '/stack-cage-1 ` + fixture.InAnHourText + `\n/stack-host-1 ` + fixture.NowText + `\n' ;;
  inspect\ first) echo '[{"Id":"first"}]' ;;
  inspect\ second) echo '[{"Id":"second"}]' ;;
  logs*first) echo "` + fixture.Message + `" ;;
  logs*second) echo "` + fixture.Reply + `" >&2 ;;
  events*) echo "$*" ;;
esac
`

// anEngine puts the fake engine first on PATH and hands back the file it records its calls in.
func anEngine(t *testing.T) string {
	t.Helper()
	bin := t.TempDir()
	// Stop when the fake stays unwritten
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(fakeDocker), 0o755); err != nil { //nolint:gosec // the test runs its fake
		t.Fatalf("Setup: %v", err)
	}
	calls := filepath.Join(t.TempDir(), "calls.log")
	t.Setenv("CALLS", calls)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return calls
}

// read hands back every file below a folder by its slash path, with its content.
func read(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	folder := os.DirFS(dir)
	err := fs.WalkDir(folder, ".", func(path string, d fs.DirEntry, err error) error {
		// Hand back a folder that fails to read, and step into every folder
		if err != nil || d.IsDir() {
			return err
		}
		content, err := fs.ReadFile(folder, path)
		files[path] = string(content)
		return err
	})
	// Stop when the folder fails to read
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	return files
}

// The engine's view holds its info, each container's state and log by the container's name, and the events about
// the stack from the moment its first container came to be until now.
func TestEngineWritesEachContainersStateAndLogAndTheStacksEvents(t *testing.T) {
	anEngine(t)
	dir := t.TempDir()

	err := cagelogs.Engine(t.Context(), fixture.HomeDir, dir)

	// Stop when the collection fails
	if err != nil {
		t.Fatalf("Engine() = %v", err)
	}
	files := read(t, dir)
	events := files["events.txt"]
	delete(files, "events.txt")
	want := map[string]string{
		"docker-info.txt":           "engine\n",
		"stack-cage-1/inspect.json": "[{\"Id\":\"first\"}]\n",
		"stack-cage-1/logs.txt":     fixture.Message + "\n",
		"stack-host-1/inspect.json": "[{\"Id\":\"second\"}]\n",
		"stack-host-1/logs.txt":     fixture.Reply + "\n",
	}
	// Require the info and every container's state and log
	if diff := cmp.Diff(want, files); diff != "" {
		t.Errorf("files (-want +got):\n%s", diff)
	}
	stack := "--filter label=com.docker.compose.project.working_dir=" + filepath.Join(fixture.HomeDir, ".devcontainer")
	// Require the stack's events since its first container
	if !strings.HasPrefix(events, "events --since "+fixture.NowText+" --until ") || !strings.HasSuffix(events, stack+"\n") {
		t.Errorf("events.txt = %q, want the stack's events since %s", events, fixture.NowText)
	}
}

// Collecting the engine's view only reads, so the stack stays as it was.
func TestEngineOnlyReads(t *testing.T) {
	calls := anEngine(t)

	err := cagelogs.Engine(t.Context(), fixture.HomeDir, t.TempDir())

	// Stop when the collection fails
	if err != nil {
		t.Fatalf("Engine() = %v", err)
	}
	recorded, _ := os.ReadFile(calls)
	// Require every call to be one that reads
	for line := range strings.Lines(string(recorded)) {
		// Name a call whose verb changes the engine's state
		if verb, _, _ := strings.Cut(strings.TrimSpace(line), " "); !slices.Contains([]string{"events", "info", "inspect", "logs", "ps"}, verb) {
			t.Errorf("called docker %q, want reading calls alone", strings.TrimSpace(line))
		}
	}
}

// A stack free of containers leaves the engine's info alone, since its events start with a container.
func TestEngineOfAnEmptyStackWritesTheInfoAlone(t *testing.T) {
	anEngine(t)
	t.Setenv("PATH", writeEmptyPS(t)+string(os.PathListSeparator)+os.Getenv("PATH"))
	dir := t.TempDir()

	err := cagelogs.Engine(t.Context(), fixture.HomeDir, dir)

	// Require the info alone
	if diff := cmp.Diff(map[string]string{"docker-info.txt": "engine\n"}, read(t, dir)); err != nil || diff != "" {
		t.Errorf("Engine() = %v, files (-want +got):\n%s", err, diff)
	}
}

// writeEmptyPS writes an engine that lists no containers and answers every other call as the fake does.
func writeEmptyPS(t *testing.T) string {
	t.Helper()
	bin := t.TempDir()
	script := "#!/bin/sh\n" + `case "$1" in ps) ;; info) echo engine ;; esac` + "\n"
	// Stop when the engine stays unwritten
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0o755); err != nil { //nolint:gosec // the test runs its fake
		t.Fatalf("Setup: %v", err)
	}
	return bin
}

// The files o3s keeps for the home come along by their names, and one the home lacks stays out.
func TestFilesCopiesTheLogsThatExist(t *testing.T) {
	state := t.TempDir()
	kept := filepath.Join(state, "cage.log")
	// Stop when the log stays unwritten
	if err := os.WriteFile(kept, []byte(fixture.Message), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	dir := t.TempDir()

	err := cagelogs.Files(dir, kept, filepath.Join(state, "host.log"))

	// Require the log that exists alone
	if diff := cmp.Diff(map[string]string{"cage.log": fixture.Message}, read(t, dir)); err != nil || diff != "" {
		t.Errorf("Files() = %v, files (-want +got):\n%s", err, diff)
	}
}

// A folder carried as an archive arrives whole, its folders included.
func TestArchiveCarriesTheFolderToExtract(t *testing.T) {
	src := t.TempDir()
	// Stop when the folder stays unwritten
	if err := os.MkdirAll(filepath.Join(src, "stack-cage-1"), 0o700); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Write every file the folder holds
	for name, content := range map[string]string{"cage.log": fixture.Message, "stack-cage-1/logs.txt": fixture.Reply} {
		// Stop when a file stays unwritten
		if err := os.WriteFile(filepath.Join(src, name), []byte(content), 0o600); err != nil {
			t.Fatalf("Setup: %v", err)
		}
	}
	var archive bytes.Buffer
	// Stop when the archive fails
	if err := cagelogs.Archive(&archive, src); err != nil {
		t.Fatalf("Setup: Archive() = %v", err)
	}
	dst := t.TempDir()

	err := cagelogs.Extract(&archive, dst)

	// Require every file in its place
	if diff := cmp.Diff(read(t, src), read(t, dst)); err != nil || diff != "" {
		t.Errorf("Extract() = %v, files (-want +got):\n%s", err, diff)
	}
}

// An archive whose entry reaches outside the folder is turned away, and the file stays unwritten.
func TestExtractKeepsEveryEntryInside(t *testing.T) {
	var archive bytes.Buffer
	w := tar.NewWriter(&archive)
	_ = w.WriteHeader(&tar.Header{Name: "../outside.log", Mode: 0o600, Size: int64(len(fixture.Message)), Typeflag: tar.TypeReg})
	_, _ = w.Write([]byte(fixture.Message))
	_ = w.Close()
	parent := t.TempDir()
	dst := filepath.Join(parent, "logs")
	// Stop when the folder fails to appear
	if err := os.Mkdir(dst, 0o700); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	err := cagelogs.Extract(&archive, dst)

	// Require the entry turned away and nothing written beside the folder
	if _, statErr := os.Stat(filepath.Join(parent, "outside.log")); err == nil || statErr == nil {
		t.Errorf("Extract() = %v with the file outside %v, want it turned away", err, statErr)
	}
}

//go:build unix

package homeview_test

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/homeview"
	"github.com/agentic-software-engineers/o3s/internal/host"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
)

// file is a file of a tree as a test compares it: its content and its permissions.
type file struct {
	Data string
	Mode fs.FileMode
}

// write lays out files below a folder, each with its permissions, making the folders they need.
func write(t *testing.T, dir string, files map[string]file) {
	t.Helper()
	// Write every file
	for name, f := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		// Stop when a folder or a file fails to appear
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o750), os.WriteFile(path, []byte(f.Data), f.Mode)); err != nil {
			t.Fatalf("Setup: %v", err)
		}
	}
}

// tree reads every regular file below a folder, by its slash-separated name.
func tree(t *testing.T, dir string) map[string]file {
	t.Helper()
	out := map[string]file{}
	files := os.DirFS(dir)
	err := fs.WalkDir(files, ".", func(name string, d fs.DirEntry, err error) error {
		// Pass over folders, and hand back a walk that fails
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(files, name)
		info, _ := d.Info()
		out[name] = file{Data: string(data), Mode: info.Mode()}
		return err
	})
	// Stop when the tree fails to read
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	return out
}

// aHostHome lays out a home on the host with its settings, its stack, its list of filled secrets, the values compose
// reads, and the proxy's CA certificate, and hands back the home's folder and the certificate's path.
func aHostHome(t *testing.T) (string, string) {
	t.Helper()
	home, proxy := t.TempDir(), t.TempDir()
	write(t, home, map[string]file{
		"o3s.json":                        {`{"hosts": []}`, 0o644},
		"o3s.code-workspace":              {`{"folders": []}`, 0o644},
		".devcontainer/devcontainer.json": {`{"name": "o3s"}`, 0o644},
		".devcontainer/cage/start.sh":     {"#!/bin/sh\n", 0o755},
		".devcontainer/.env":              {"O3S_SOCKETS=" + fixture.SocketDir + "\n", 0o644},
		"secrets.filled":                  {fixture.Secret + "=" + fixture.SecretMarker + "\n", 0o644},
	})
	cert := host.CertFile(proxy)
	write(t, proxy, map[string]file{"ca.crt": {fixture.Message, 0o644}})
	return home, cert
}

// aView writes the view of a host's home and hands back the archive.
func aView(t *testing.T, home, cert string) []byte {
	t.Helper()
	var buf bytes.Buffer
	// Stop when the view fails to write
	if err := homeview.Write(&buf, home, cert); err != nil {
		t.Fatalf("Setup: Write() = %v", err)
	}
	return buf.Bytes()
}

// aGuest gives a test the place a VM keeps what it receives.
func aGuest(t *testing.T) homeview.Place {
	t.Helper()
	return homeview.Place{Home: filepath.Join(t.TempDir(), "o3s"), Proxy: filepath.Join(t.TempDir(), "proxy")}
}

// A home's view reaches the VM whole: every file with its permissions, the list of filled secrets among them, and the
// proxy's certificate, without the values the host keeps for itself.
func TestAViewReachesTheVMWhole(t *testing.T) {
	home, cert := aHostHome(t)
	guest := aGuest(t)
	want := tree(t, home)
	delete(want, host.EnvName)

	err := homeview.Receive(bytes.NewReader(aView(t, home, cert)), guest)

	// Stop when the view fails to arrive
	if err != nil {
		t.Fatalf("Receive() = %v", err)
	}
	got := tree(t, guest.Home)
	// Require every file of the home with its permissions, and none of the host's values
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("the VM's home (-want +got):\n%s", diff)
	}
	// Require the proxy's certificate
	if crt, err := os.ReadFile(host.CertFile(guest.Proxy)); err != nil || string(crt) != fixture.Message {
		t.Errorf("the VM's certificate = %q, %v, want %q", crt, err, fixture.Message)
	}
}

// A view carries the home's folders and regular files and the certificate, and leaves out the values the host keeps for
// itself and every link, which might lead anywhere on the host.
func TestWriteCarriesTheHomeWithoutItsValuesOrLinks(t *testing.T) {
	home, cert := aHostHome(t)
	// Stop when the link fails to appear
	if err := os.Symlink(cert, filepath.Join(home, "linked")); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	view := aView(t, home, cert)

	var names []string
	r := tar.NewReader(bytes.NewReader(view))
	// Read every entry's name
	for {
		h, err := r.Next()
		// End at the archive's end
		if err != nil {
			break
		}
		names = append(names, h.Name)
	}
	want := []string{
		"o3s", "o3s/.devcontainer", "o3s/.devcontainer/cage", "o3s/.devcontainer/cage/start.sh",
		"o3s/.devcontainer/devcontainer.json", "o3s/o3s.code-workspace", "o3s/o3s.json", "o3s/secrets.filled", "ca.crt",
	}
	// Require the home's folders and files and the certificate alone
	if diff := cmp.Diff(want, names); diff != "" {
		t.Errorf("the view's entries (-want +got):\n%s", diff)
	}
}

// vanishing is a home whose file of the name given goes away once its folder lists it, as a writer's temporary file
// does when the writer renames it into place.
type vanishing struct {
	fs.FS
	gone string
}

// Open opens a file of the home, and finds the vanishing file gone.
func (v vanishing) Open(name string) (fs.File, error) {
	// Report the vanishing file as gone
	if name == v.gone {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
	}
	return v.FS.Open(name)
}

// A view passes over a file that goes away between its folder's listing and its read, and carries the rest of the home.
func TestWriteCarriesTheHomePastAFileThatGoesAway(t *testing.T) {
	home, _ := aHostHome(t)
	temp := "." + secrets.FilledFile + ".1"
	write(t, home, map[string]file{temp: {fixture.Secret + "=" + fixture.SecretMarker + "\n", 0o644}})
	var buf bytes.Buffer

	err := homeview.WriteFiles(&buf, vanishing{FS: os.DirFS(home), gone: temp}, []byte(fixture.Message))

	// Stop when the view fails to write
	if err != nil {
		t.Fatalf("WriteFiles() = %v, want the view without the file that went away", err)
	}
	want := []string{
		"o3s", "o3s/.devcontainer", "o3s/.devcontainer/cage", "o3s/.devcontainer/cage/start.sh",
		"o3s/.devcontainer/devcontainer.json", "o3s/o3s.code-workspace", "o3s/o3s.json", "o3s/secrets.filled", "ca.crt",
	}
	// Require the home's folders and files apart from the one that went away, and the certificate
	if diff := cmp.Diff(want, names(t, buf.Bytes())); diff != "" {
		t.Errorf("the view's entries (-want +got):\n%s", diff)
	}
}

// names reads the name of every entry of a view.
func names(t *testing.T, view []byte) []string {
	t.Helper()
	var out []string
	r := tar.NewReader(bytes.NewReader(view))
	// Read every entry's name up to the archive's end
	for {
		h, err := r.Next()
		// End at the archive's end
		if errors.Is(err, io.EOF) {
			return out
		}
		// Stop when the archive fails to read
		if err != nil {
			t.Fatalf("read the view: %v", err)
		}
		out = append(out, h.Name)
	}
}

// entry is one entry of a view a test writes by hand.
type entry struct {
	name     string
	typeflag byte
	data     string
	link     string
}

// archive writes entries as a tar archive.
func archive(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := tar.NewWriter(&buf)
	// Write every entry
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Typeflag: e.typeflag, Mode: 0o644, Size: int64(len(e.data)), Linkname: e.link}
		// Stop when the entry fails to write
		if err := w.WriteHeader(h); err != nil {
			t.Fatalf("Setup: %v", err)
		}
		_, err := io.WriteString(w, e.data)
		// Stop when the content fails to write
		if err != nil {
			t.Fatalf("Setup: %v", err)
		}
	}
	// Stop when the archive fails to close
	if err := w.Close(); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return buf.Bytes()
}

// A view whose entry would land outside the home, or would make a link, is turned away, leaving everything outside the
// home as it was.
func TestReceiveTurnsAwayAnEntryOutsideTheHome(t *testing.T) {
	tests := map[string]entry{
		"a parent folder":          {name: "o3s/../outside", typeflag: tar.TypeReg, data: fixture.Message},
		"an absolute path":         {name: "/tmp/outside", typeflag: tar.TypeReg, data: fixture.Message},
		"a name the view lacks":    {name: "outside", typeflag: tar.TypeReg, data: fixture.Message},
		"a symbolic link":          {name: "o3s/linked", typeflag: tar.TypeSymlink, link: "/etc/passwd"},
		"a hard link":              {name: "o3s/linked", typeflag: tar.TypeLink, link: "o3s/o3s.json"},
		"a folder outside":         {name: "o3s/../../outside", typeflag: tar.TypeDir},
		"a name with a dot step":   {name: "o3s/./o3s.json", typeflag: tar.TypeReg, data: fixture.Message},
		"the receive's own folder": {name: "o3s/.o3s-receiving", typeflag: tar.TypeDir},
		"a marker beside the home": {name: "marker", typeflag: tar.TypeReg, data: fixture.SecretMarker},
	}
	// Send every entry in a view of its own
	for label, e := range tests {
		t.Run(label, func(t *testing.T) {
			guest := aGuest(t)
			outside := filepath.Dir(guest.Home)
			before := tree(t, outside)

			err := homeview.Receive(bytes.NewReader(archive(t, entry{name: "o3s", typeflag: tar.TypeDir}, e)), guest)

			// Require the entry turned away
			if !errors.Is(err, homeview.ErrEntry) {
				t.Errorf("Receive(%s) = %v, want ErrEntry", e.name, err)
			}
			// Require everything outside the home as it was
			if diff := cmp.Diff(before, tree(t, outside)); diff != "" {
				t.Errorf("outside the home (-before +after):\n%s", diff)
			}
		})
	}
}

// A link the VM's home holds where the view names a folder gives way to the folder, so the view's files land in the
// home and the link's target stays as it was.
func TestReceiveReplacesALinkInTheHome(t *testing.T) {
	home, cert := aHostHome(t)
	guest := aGuest(t)
	target := t.TempDir()
	// Stop when the link fails to appear
	if err := errors.Join(os.MkdirAll(guest.Home, 0o750), os.Symlink(target, filepath.Join(guest.Home, ".devcontainer"))); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	err := homeview.Receive(bytes.NewReader(aView(t, home, cert)), guest)

	info, statErr := os.Lstat(filepath.Join(guest.Home, ".devcontainer"))
	// Require a folder in place of the link
	if err != nil || statErr != nil || !info.IsDir() {
		t.Errorf("Receive() = %v, .devcontainer = %v, %v, want a folder", err, info, statErr)
	}
	// Require the link's target untouched
	if got := tree(t, target); len(got) != 0 {
		t.Errorf("the link's target holds %v, want it empty", got)
	}
}

// A file the host removed leaves the VM's home too, while the values the VM writes for itself stay.
func TestReceiveRemovesWhatTheHostRemoved(t *testing.T) {
	home, cert := aHostHome(t)
	guest := aGuest(t)
	values := "O3S_STACK=o3s\n"
	write(t, guest.Home, map[string]file{"stale.json": {"{}", 0o644}, "gone/old.sh": {"", 0o755}, host.EnvName: {values, 0o644}})

	err := homeview.Receive(bytes.NewReader(aView(t, home, cert)), guest)

	got := tree(t, guest.Home)
	_, staleLeft := got["stale.json"]
	_, goneErr := os.Stat(filepath.Join(guest.Home, "gone"))
	// Require the removed file and folder gone
	if err != nil || staleLeft || !errors.Is(goneErr, fs.ErrNotExist) {
		t.Errorf("Receive() = %v, stale.json left %v, gone/ %v, want both gone", err, staleLeft, goneErr)
	}
	// Require the VM's own values kept
	if got[host.EnvName].Data != values {
		t.Errorf("the VM's values = %q, want %q", got[host.EnvName].Data, values)
	}
}

// A view that lacks its certificate is turned away.
func TestReceiveTurnsAwayAViewWithoutItsParts(t *testing.T) {
	guest := aGuest(t)

	err := homeview.Receive(bytes.NewReader(archive(t, entry{name: "o3s", typeflag: tar.TypeDir})), guest)

	// Require the missing parts named
	if !errors.Is(err, homeview.ErrIncomplete) {
		t.Errorf("Receive() = %v, want ErrIncomplete", err)
	}
}

// A view whose folders carry a closing slash, as tar tools name folders, lands as one without.
func TestReceiveTakesFoldersNamedWithASlash(t *testing.T) {
	guest := aGuest(t)
	view := archive(t,
		entry{name: "o3s/", typeflag: tar.TypeDir}, entry{name: "o3s/.devcontainer/", typeflag: tar.TypeDir},
		entry{name: "o3s/.devcontainer/devcontainer.json", typeflag: tar.TypeReg, data: "{}"},
		entry{name: "ca.crt", typeflag: tar.TypeReg, data: fixture.Message})

	err := homeview.Receive(bytes.NewReader(view), guest)

	// Require the file in its folder
	if got := tree(t, guest.Home)[".devcontainer/devcontainer.json"]; err != nil || got.Data != "{}" {
		t.Errorf("Receive() = %v, devcontainer.json = %+v, want {}", err, got)
	}
}

// A home's file whose name looks like a step of the receive lands beside the file it resembles.
func TestReceiveKeepsAFileNamedLikeAStep(t *testing.T) {
	home, cert := aHostHome(t)
	write(t, home, map[string]file{".o3s-receive-o3s.json": {fixture.Message, 0o644}})
	guest := aGuest(t)

	err := homeview.Receive(bytes.NewReader(aView(t, home, cert)), guest)

	got := tree(t, guest.Home)
	// Require both files with their content
	if err != nil || got[".o3s-receive-o3s.json"].Data != fixture.Message || got["o3s.json"].Data != `{"hosts": []}` {
		t.Errorf("Receive() = %v, the VM's home = %v, want both files", err, got)
	}
}

// A view that lacks its certificate leaves the VM's home as it was.
func TestReceiveLeavesTheHomeForAnIncompleteView(t *testing.T) {
	guest := aGuest(t)
	write(t, guest.Home, map[string]file{"o3s.json": {fixture.Message, 0o644}})
	before := tree(t, guest.Home)
	view := archive(t, entry{name: "o3s", typeflag: tar.TypeDir}, entry{name: "o3s/o3s.json", typeflag: tar.TypeReg, data: "{}"})

	err := homeview.Receive(bytes.NewReader(view), guest)

	// Require the incomplete view turned away and the home as it was
	if diff := cmp.Diff(before, tree(t, guest.Home)); !errors.Is(err, homeview.ErrIncomplete) || diff != "" {
		t.Errorf("Receive() = %v, the VM's home (-before +after):\n%s", err, diff)
	}
}

// A view whose certificate is empty counts as one that lacks it.
func TestReceiveTurnsAwayAnEmptyCertificate(t *testing.T) {
	guest := aGuest(t)
	view := archive(t, entry{name: "o3s", typeflag: tar.TypeDir},
		entry{name: "ca.crt", typeflag: tar.TypeReg})

	err := homeview.Receive(bytes.NewReader(view), guest)

	// Require the view turned away
	if !errors.Is(err, homeview.ErrIncomplete) {
		t.Errorf("Receive() = %v, want ErrIncomplete", err)
	}
}

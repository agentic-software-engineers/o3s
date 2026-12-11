// Package homeview carries the files of a home in its VM from the host, which owns them, into the VM: the view the VM
// receives, written as a tar archive the way Podman pushes its certificates into its machine on every start, and the
// watch that pushes it again whenever the home's files change, the way Kata's shim copies the files it watches.
package homeview

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strconv"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
	"github.com/agentic-software-engineers/o3s/internal/host"
	"github.com/agentic-software-engineers/o3s/internal/paths"
)

// The names a view's entries go by: the home's folder, the proxy's CA certificate, and the marker.
const (
	homeEntry   = paths.FilesFolder
	certEntry   = "ca.crt"
	markerEntry = "marker"
)

// Errors a view meets on its way into the VM.
var (
	// ErrEntry marks an entry the VM turns away: a link, a special file, or one that would land outside its place.
	ErrEntry = errors.New("the view carries an entry outside its place")
	// ErrIncomplete marks a view that lacks the proxy's certificate or the marker.
	ErrIncomplete = errors.New("the view lacks the proxy's certificate or the marker")
)

// Write writes the view of a home's files that its VM receives, as a tar archive: every folder and regular file of the
// home apart from the values compose reads on the host, the proxy's CA certificate at the path given, and the home's
// marker. Links stay out, since they might lead anywhere on the host.
func Write(w io.Writer, home, cert string) error {
	marker := host.Marker(home)
	// Turn away a home whose owner is yet to draw its marker
	if marker == "" {
		return fmt.Errorf("%w in %s", host.ErrNoMarker, home)
	}
	crt, err := os.ReadFile(cert)
	// Hand back a certificate that fails to read
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(home)
	// Hand back a home that fails to open
	if err != nil {
		return err
	}
	defer root.Close()
	tw := tar.NewWriter(w)
	files := root.FS()
	err = fs.WalkDir(files, ".", func(name string, d fs.DirEntry, err error) error {
		// Hand back a folder that fails to read
		if err != nil {
			return err
		}
		info, err := d.Info()
		// Hand back an entry that fails to describe itself
		if err != nil {
			return err
		}
		entry := path.Join(homeEntry, name)
		// Carry folders and regular files, and pass over the host's own values, links and special files
		switch {
		case d.IsDir():
			return tw.WriteHeader(&tar.Header{Name: entry, Typeflag: tar.TypeDir, Mode: int64(info.Mode().Perm())})
		case name == host.EnvName || !info.Mode().IsRegular():
			return nil
		}
		data, err := fs.ReadFile(files, name)
		// Hand back a file that fails to read
		if err != nil {
			return err
		}
		return add(tw, entry, data, info.Mode().Perm())
	})
	// Hand back a home that fails to carry over
	if err != nil {
		return err
	}
	// Hand back a certificate or a marker that fails to carry over
	if err := errors.Join(add(tw, certEntry, crt, 0o644), add(tw, markerEntry, []byte(marker), 0o600)); err != nil {
		return err
	}
	return tw.Close()
}

// add writes a regular file into the archive.
func add(tw *tar.Writer, name string, data []byte, mode fs.FileMode) error {
	// Hand back a header that fails to write
	if err := tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: int64(mode), Size: int64(len(data))}); err != nil {
		return err
	}
	_, err := tw.Write(data)
	return err
}

// Place is where a VM keeps what it receives: the home's folder, and the folder of the proxy's CA certificate.
type Place struct {
	Home, Proxy string
}

// staging is the folder in the home a receive writes each file into before it renames the file into place, a name the
// view's entries keep clear of.
const staging = ".o3s-receiving"

// item is one entry of the home's folder a view carries: a folder, or a regular file with its content.
type item struct {
	name string
	dir  bool
	mode fs.FileMode
	data []byte
}

// view is a whole view as the VM reads it, every part checked against its place.
type view struct {
	items       []item
	crt, marker []byte
}

// Receive takes a view into its place, so the home's folder holds what the view holds. It reads and checks the whole
// view first, and leaves the home as it was where a part fails. It then writes each file in a single step, a file in
// the home's staging folder renamed into place, so a link the home holds gives way to the file, removes what the view
// left out, and keeps the marker and the certificate. The values the VM writes beside a matching marker stay.
func Receive(r io.Reader, p Place) error {
	v, err := read(r)
	// Hand back a view that fails to read or to pass its checks
	if err != nil {
		return err
	}
	// Hand back a home folder that fails to appear
	if err := os.MkdirAll(p.Home, 0o755); err != nil { //nolint:gosec // the cage's user reads the home through its mount
		return err
	}
	root, err := os.OpenRoot(p.Home)
	// Hand back a home folder that fails to open
	if err != nil {
		return err
	}
	defer root.Close()
	// Hand back a home whose files fail to land
	if err := apply(root, v.items); err != nil {
		return err
	}
	// Hand back a certificate folder that fails to appear
	if err := os.MkdirAll(p.Proxy, 0o700); err != nil {
		return err
	}
	// Hand back a certificate that fails to land
	if err := atomicfile.Write(host.CertFile(p.Proxy), v.crt, 0o644); err != nil {
		return err
	}
	return host.Keep(p.Home, string(v.marker))
}

// read reads a whole view and checks every entry against its place, and the view for its certificate and its marker.
func read(r io.Reader) (view, error) {
	var v view
	tr := tar.NewReader(r)
	// Take in every entry up to the archive's end
	for {
		h, err := tr.Next()
		// End at the archive's end
		if errors.Is(err, io.EOF) {
			break
		}
		// Hand back an archive that fails to read
		if err != nil {
			return view{}, err
		}
		name, err := placed(h)
		// Hand back an entry outside its place
		if err != nil {
			return view{}, err
		}
		data, err := io.ReadAll(tr)
		// Hand back content that fails to arrive
		if err != nil {
			return view{}, err
		}
		// Keep each entry where it belongs: the certificate and the marker apart, the home's files in their list
		switch name {
		case certEntry:
			v.crt = data
		case markerEntry:
			v.marker = data
		default:
			v.items = append(v.items, item{name: name, dir: h.Typeflag == tar.TypeDir, mode: h.FileInfo().Mode().Perm(), data: data})
		}
	}
	_, _ = io.Copy(io.Discard, r)
	// Turn away a view that lacks its certificate or its marker
	if len(v.crt) == 0 || len(v.marker) == 0 {
		return view{}, ErrIncomplete
	}
	return v, nil
}

// apply lays the view's folders and files into the home through its staging folder, and removes what the view left
// out, the staging folder among them.
func apply(root *os.Root, items []item) error {
	// Hand back a staging folder that fails to start empty
	if err := errors.Join(root.RemoveAll(staging), root.Mkdir(staging, 0o700)); err != nil {
		return err
	}
	kept := map[string]bool{".": true, host.EnvName: true}
	// Lay every folder and file into place
	for i, it := range items {
		kept[it.name] = true
		var err error
		// Make a folder open to its owner, who writes the view into it, and write a file through the staging folder
		if it.dir {
			err = folder(root, it.name, it.mode|0o700)
		} else {
			err = put(root, it, path.Join(staging, strconv.Itoa(i)))
		}
		// Hand back an entry that fails to land
		if err != nil {
			return err
		}
	}
	return prune(root, kept)
}

// placed checks an entry against its place, a folder or a regular file under the home's name, or the certificate or
// the marker, and hands back its name within the home for a file of the home.
func placed(h *tar.Header) (string, error) {
	// Turn away a link or a special file
	if h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeDir {
		return "", fmt.Errorf("%w: %s is a link or a special file", ErrEntry, h.Name)
	}
	entry := h.Name
	// Read a folder's name without the closing slash tar tools give it
	if h.Typeflag == tar.TypeDir {
		entry = strings.TrimSuffix(entry, "/")
	}
	// Turn away a name that leaves its folder or carries a step of its own
	if !fs.ValidPath(entry) {
		return "", fmt.Errorf("%w: %s", ErrEntry, h.Name)
	}
	// Take the certificate and the marker by their names
	if h.Typeflag == tar.TypeReg && (entry == certEntry || entry == markerEntry) {
		return entry, nil
	}
	// Take the home's folder itself
	if entry == homeEntry {
		return ".", nil
	}
	name, ok := strings.CutPrefix(entry, homeEntry+"/")
	// Turn away a name outside the home's folder, or one in the folder a receive stages its files in
	if !ok || name == staging || strings.HasPrefix(name, staging+"/") {
		return "", fmt.Errorf("%w: %s", ErrEntry, h.Name)
	}
	return name, nil
}

// folder makes a folder in the home where it lacks one, in place of a file or a link the home holds there, open to its
// owner, who writes the view into it.
func folder(root *os.Root, name string, mode fs.FileMode) error {
	info, err := root.Lstat(name)
	// Keep a folder that stands
	if err == nil && info.IsDir() {
		return nil
	}
	// Clear a file or a link out of the folder's way
	if err == nil {
		// Hand back an entry that stays in the way
		if err := root.RemoveAll(name); err != nil {
			return err
		}
	}
	return root.Mkdir(name, mode)
}

// put writes a file into the home in a single step, the file written at its staging name and renamed into place, so a
// link the home holds there gives way to the file. A file that holds the content already stays as it is.
func put(root *os.Root, it item, staged string) error {
	info, err := root.Lstat(it.name)
	// Leave a regular file whose content and permissions match as it is
	if err == nil && info.Mode().IsRegular() && info.Mode().Perm() == it.mode && same(root, it) {
		return nil
	}
	// Clear a folder out of the file's way
	if err == nil && info.IsDir() {
		// Hand back a folder that stays in the way
		if err := root.RemoveAll(it.name); err != nil {
			return err
		}
	}
	f, err := root.OpenFile(staged, os.O_WRONLY|os.O_CREATE|os.O_EXCL, it.mode)
	// Hand back a file that fails to open
	if err != nil {
		return err
	}
	_, err = f.Write(it.data)
	// Hand back content that fails to land with its permissions
	if err = errors.Join(err, f.Chmod(it.mode), f.Close()); err != nil {
		return err
	}
	return root.Rename(staged, it.name)
}

// same reports whether the home's file holds the item's content.
func same(root *os.Root, it item) bool {
	have, err := root.ReadFile(it.name)
	return err == nil && bytes.Equal(have, it.data)
}

// prune removes every entry of the home the view left out, apart from the values the VM writes.
func prune(root *os.Root, kept map[string]bool) error {
	var gone []string
	err := fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		// Hand back a folder that fails to read
		if err != nil {
			return err
		}
		// Keep an entry the view carries
		if kept[name] {
			return nil
		}
		gone = append(gone, name)
		// Take a folder the view left out away whole
		if d.IsDir() {
			return fs.SkipDir
		}
		return nil
	})
	// Hand back a home that fails to read
	if err != nil {
		return err
	}
	// Remove every entry the view left out
	for _, name := range gone {
		// Hand back an entry that stays
		if err := root.RemoveAll(name); err != nil {
			return err
		}
	}
	return nil
}

package job

import (
	"archive/tar"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// ErrEntry marks an entry that stays out of a folder carried into a VM: a link, a special file, or one that would land
// outside its folder.
var ErrEntry = errors.New("the entry is a link, a special file or lies outside its folder")

// writable keeps a folder open to its owner, who lays its entries into it.
const writable = 0o700

// Pack writes files by their slash-separated paths as a tar archive, each readable by all, in the order of their paths.
func Pack(w io.Writer, files map[string][]byte) error {
	tw := tar.NewWriter(w)
	// Write each file in the order of its path
	for _, name := range slices.Sorted(maps.Keys(files)) {
		// Hand back a file that fails to write
		if err := add(tw, name, files[name], 0o644); err != nil {
			return err
		}
	}
	return tw.Close()
}

// PackFolder writes every folder and regular file below a folder as a tar archive, each with its permissions, and
// turns away a link or a special file, since a link might lead anywhere on the host.
func PackFolder(w io.Writer, dir string) error {
	root, err := os.OpenRoot(dir)
	// Hand back a folder that fails to open
	if err != nil {
		return err
	}
	defer root.Close()
	tw := tar.NewWriter(w)
	files := root.FS()
	err = fs.WalkDir(files, ".", func(name string, d fs.DirEntry, err error) error {
		// Hand back a folder that fails to read, and pass over the folder itself
		if err != nil || name == "." {
			return err
		}
		info, err := d.Info()
		// Hand back an entry that fails to describe itself
		if err != nil {
			return err
		}
		// Carry folders and regular files, and turn away links and special files
		switch {
		case d.IsDir():
			return tw.WriteHeader(&tar.Header{Name: name + "/", Typeflag: tar.TypeDir, Mode: int64(info.Mode().Perm())})
		case !info.Mode().IsRegular():
			return fmt.Errorf("%w: %s", ErrEntry, name)
		}
		data, err := fs.ReadFile(files, name)
		// Hand back a file that fails to read
		if err != nil {
			return err
		}
		return add(tw, name, data, info.Mode().Perm())
	})
	// Hand back a folder that fails to carry over
	if err != nil {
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

// Unpack lays the folders and regular files of a tar archive out below a folder, each with its permissions save the
// right of others to write, and turns away a link, a special file or an entry that leaves the folder.
func Unpack(r io.Reader, dir string) error {
	root, err := os.OpenRoot(dir)
	// Hand back a folder that fails to open
	if err != nil {
		return err
	}
	defer root.Close()
	return walk(r, func(h *tar.Header, name string, body io.Reader) error {
		mode := h.FileInfo().Mode().Perm() &^ 0o022
		// Make a folder open to its owner, and write a file in a folder of its own
		if h.Typeflag == tar.TypeDir {
			return root.MkdirAll(name, mode|writable)
		}
		// Hand back a file's folder that fails to appear
		if err := root.MkdirAll(path.Dir(name), 0o755); err != nil {
			return err
		}
		f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		// Hand back a file that fails to open
		if err != nil {
			return err
		}
		_, err = io.Copy(f, body)
		return errors.Join(err, f.Chmod(mode), f.Close())
	})
}

// ReadImage reads the files of a job's image from a tar archive, by their slash-separated paths, under the tag given.
func ReadImage(r io.Reader, tag string) (Image, error) {
	img := Image{Tag: tag, Files: map[string][]byte{}}
	err := walk(r, func(h *tar.Header, name string, body io.Reader) error {
		// Pass over a folder, which its files' paths name already
		if h.Typeflag == tar.TypeDir {
			return nil
		}
		data, err := io.ReadAll(body)
		img.Files[name] = data
		return err
	})
	return img, err
}

// Receive lays a folder from a tar archive out below the root under its name, in place of the folder it held under
// that name before, and hands back where it lies. The folder appears whole or not at all.
func Receive(r io.Reader, root, name string) (string, error) {
	// Turn away a name that leaves the root or reaches below it
	if !fs.ValidPath(name) || name == "." || strings.Contains(name, "/") {
		return "", fmt.Errorf("%w: %s", ErrEntry, name)
	}
	// Hand back a root that fails to appear
	if err := os.MkdirAll(root, 0o755); err != nil { //nolint:gosec // the job's containers read the shares
		return "", err
	}
	staging, err := os.MkdirTemp(root, "."+name+"-")
	// Hand back a staging folder that fails to appear
	if err != nil {
		return "", err
	}
	// Open the folder to the job's containers, and lay the archive out in it
	if err := errors.Join(os.Chmod(staging, 0o755), Unpack(r, staging)); err != nil { //nolint:gosec // the job's containers read the shares
		return "", errors.Join(err, os.RemoveAll(staging))
	}
	target := filepath.Join(root, name)
	old := staging + ".old"
	err = os.Rename(target, old)
	moved := err == nil
	// Hand back an earlier folder that stays in the way
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", errors.Join(err, os.RemoveAll(staging))
	}
	// Put the new folder in place, and hand back a folder that stays out of place
	if err := os.Rename(staging, target); err != nil {
		// Put the earlier folder back where it moved aside
		if moved {
			err = errors.Join(err, os.Rename(old, target))
		}
		return "", errors.Join(err, os.RemoveAll(staging))
	}
	return target, os.RemoveAll(old)
}

// walk hands each folder and regular file of a tar archive to the step with its checked name, and turns away a link,
// a special file or an entry that leaves its folder.
func walk(r io.Reader, step func(h *tar.Header, name string, body io.Reader) error) error {
	tr := tar.NewReader(r)
	// Take each entry up to the archive's end
	for {
		h, err := tr.Next()
		// Finish at the archive's end
		if errors.Is(err, io.EOF) {
			return nil
		}
		// Hand back an archive that fails to read
		if err != nil {
			return err
		}
		name := strings.TrimSuffix(h.Name, "/")
		// Turn away a link, a special file, or a name that leaves the folder
		if (h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeDir) || !fs.ValidPath(name) || name == "." {
			return fmt.Errorf("%w: %s", ErrEntry, h.Name)
		}
		// Hand back an entry that fails to land
		if err := step(h, name, tr); err != nil {
			return err
		}
	}
}

// Package cagelogs collects what o3s and the container engine recorded about a home's cage into a folder, reading alone,
// so the cage and its stack stay as they were.
package cagelogs

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/restart"
)

// Files copies each file o3s keeps for the home into the folder under its own name, leaving out one the home lacks.
func Files(dir string, paths ...string) error {
	root, err := os.OpenRoot(dir)
	// Hand back a folder that fails to open
	if err != nil {
		return err
	}
	defer root.Close()
	var errs []error
	// Copy every file the home holds
	for _, path := range paths {
		content, err := os.ReadFile(path)
		// Leave out a file the home lacks
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		// Note a file that fails to read, and go on with the rest
		if err != nil {
			errs = append(errs, err)
			continue
		}
		errs = append(errs, root.WriteFile(filepath.Base(path), content, 0o600))
	}
	return errors.Join(errs...)
}

// Engine writes the engine's view of the home's stack into the folder: the engine's info, every container of the
// stack with its state and its log in a folder by its name, and the engine's events about the stack from the moment its
// first container came to be until now. A step that fails leaves its note in its file and the others go on.
func Engine(ctx context.Context, home, dir string) error {
	errs := []error{toFile(ctx, filepath.Join(dir, "docker-info.txt"), "info")}
	ids, err := restart.All(ctx, home)
	// Hand back an engine that fails to list the stack, or a stack free of containers
	if err != nil || len(ids) == 0 {
		return errors.Join(append(errs, err)...)
	}
	names, err := docker(ctx, append([]string{"inspect", "--format", "{{.Name}} {{.Created}}"}, ids...)...)
	// Hand back containers whose names stay unread
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	var created []time.Time
	// Write every container's state and log in a folder by its name
	for i, line := range strings.Split(strings.TrimSpace(names), "\n") {
		name, at, _ := strings.Cut(line, " ")
		// Leave out a line past the containers asked about
		if i >= len(ids) || name == "" {
			continue
		}
		folder := filepath.Join(dir, filepath.Base(strings.TrimPrefix(name, "/")))
		// Note a folder that fails to appear, and go on with the next container
		if err := os.MkdirAll(folder, 0o700); err != nil {
			errs = append(errs, err)
			continue
		}
		errs = append(errs,
			toFile(ctx, filepath.Join(folder, "inspect.json"), "inspect", ids[i]),
			toFile(ctx, filepath.Join(folder, "logs.txt"), "logs", "--timestamps", ids[i]))
		// Take the moment the container came to be, where it reads as one
		if t, err := time.Parse(time.RFC3339Nano, at); err == nil {
			created = append(created, t)
		}
	}
	// Leave out the events where no container named its creation
	if len(created) == 0 {
		return errors.Join(errs...)
	}
	since := slices.MinFunc(created, time.Time.Compare).UTC().Format(time.RFC3339Nano)
	until := time.Now().UTC().Format(time.RFC3339Nano)
	errs = append(errs, toFile(ctx, filepath.Join(dir, "events.txt"), "events", "--since", since, "--until", until, "--filter", restart.Stack(home)))
	return errors.Join(errs...)
}

// docker runs one of the engine's reading commands and hands back what it printed.
func docker(ctx context.Context, args ...string) (string, error) {
	var out strings.Builder
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdout = &out
	// Hand back the command that failed by its arguments
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("docker %s: %w", strings.Join(args, " "), err)
	}
	return out.String(), nil
}

// toFile runs one of the engine's reading commands with what it prints, on stdout and stderr alike, in a file.
func toFile(ctx context.Context, path string, args ...string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	// Hand back a file that fails to open
	if err != nil {
		return err
	}
	defer f.Close()
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdout, cmd.Stderr = f, f
	// Hand back the command that failed by its arguments
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("docker %s: %w", strings.Join(args, " "), err)
	}
	return nil
}

// Archive writes the folder as a tar archive, the shape docker cp hands a folder over in.
func Archive(w io.Writer, dir string) error {
	tw := tar.NewWriter(w)
	// Hand back a folder that fails to go into the archive
	if err := tw.AddFS(os.DirFS(dir)); err != nil {
		return err
	}
	return tw.Close()
}

// Extract unpacks a tar archive into the folder, turning away an entry that would land outside it.
func Extract(r io.Reader, dir string) error {
	root, err := os.OpenRoot(dir)
	// Hand back a folder that fails to open
	if err != nil {
		return err
	}
	defer root.Close()
	tr := tar.NewReader(r)
	// Unpack every entry until the archive ends
	for {
		h, err := tr.Next()
		// Finish at the archive's end, reading the padding past it so the writer ends too
		if errors.Is(err, io.EOF) {
			_, err = io.Copy(io.Discard, r)
			return err
		}
		// Hand back an archive that fails to read
		if err != nil {
			return err
		}
		name := filepath.FromSlash(h.Name)
		// Unpack folders and files, and leave out every other kind of entry
		switch h.Typeflag {
		case tar.TypeDir:
			err = root.MkdirAll(name, 0o700)
		case tar.TypeReg:
			err = extractFile(root, name, tr)
		}
		// Hand back an entry that fails to land in the folder
		if err != nil {
			return err
		}
	}
}

// extractFile writes one file of the archive inside the folder, making the folder it sits in.
func extractFile(root *os.Root, name string, r io.Reader) error {
	// Hand back a folder for the file that fails to appear
	if err := root.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		return err
	}
	f, err := root.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	// Hand back a file that fails to open
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, r)
	return err
}

// Package fetch downloads files of any size, streaming each to disk and checking it against its pinned checksum.
package fetch

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/report"
)

// ErrChecksum marks a download that differs from its pinned checksum.
var ErrChecksum = errors.New("differs from its pinned checksum")

// client reaches web addresses and file addresses alike, so a local file stands in for a download.
var client = func() *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.RegisterProtocol("file", http.NewFileTransport(localFiles{}))
	return &http.Client{Transport: t}
}()

// FileURL is the address of a local file, its path with forward slashes below the scheme's root.
func FileURL(path string) string {
	slashed := filepath.ToSlash(path)
	// Root a path that starts at its volume, as a Windows path does
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	return "file://" + slashed
}

// localFiles reads the files that file addresses name, each address's path a path on this machine.
type localFiles struct{}

// Open opens the file at an address's path, read as a path that names its volume where it holds one.
func (localFiles) Open(name string) (http.File, error) {
	p := filepath.FromSlash(name)
	// Read a path that names its volume without the root the address puts before it
	if filepath.VolumeName(p[1:]) != "" {
		p = p[1:]
	}
	return os.Open(p)
}

// File downloads a URL to dst and checks it against a SHA-256 checksum, writing beside dst and moving the file into
// place once it matches, so dst holds a whole and checked file or stays as it was. The step the context's reporter runs
// moves on by the bytes, towards the size the server names.
func File(ctx context.Context, url, sum, dst string) error {
	body, size, err := sized(ctx, url)
	// Hand back a download out of reach
	if err != nil {
		return err
	}
	defer body.Close()
	step := report.From(ctx).Running()
	// Give the step that runs the size the server names
	if size > 0 {
		step.Size(size, report.Bytes)
	}
	meter := step.Meter()
	defer meter.Flush()
	tmp, err := os.CreateTemp(filepath.Dir(dst), "."+filepath.Base(dst)+".*")
	// Hand back a folder that refuses a new file
	if err != nil {
		return err
	}
	// Clean up the temporary file whenever it stays behind
	defer os.Remove(tmp.Name())
	h := sha256.New()
	// Hand back a download that breaks off part way
	if _, err := io.Copy(io.MultiWriter(tmp, h, meter), body); err != nil {
		return errors.Join(fmt.Errorf("download %s: %w", url, err), tmp.Close())
	}
	// Hand back a file that fails to close
	if err := tmp.Close(); err != nil {
		return err
	}
	// Turn away a download that differs from its pin
	if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, sum) {
		return fmt.Errorf("%s %w: got %s, want %s", url, ErrChecksum, got, sum)
	}
	return os.Rename(tmp.Name(), dst)
}

// Checksum reads the checksum a checksum file at a URL names, the first field of its first line.
func Checksum(ctx context.Context, url string) (string, error) {
	body, err := open(ctx, url)
	// Hand back a checksum file out of reach
	if err != nil {
		return "", err
	}
	defer body.Close()
	line, err := bufio.NewReader(body).ReadString('\n')
	fields := strings.Fields(line)
	// Turn away a file whose first line is empty
	if len(fields) == 0 {
		return "", errors.Join(fmt.Errorf("%s names no checksum", url), err)
	}
	return fields[0], nil
}

// ChecksumOf reads the checksum a list of checksums at a URL names for a file, one "checksum  name" per line, the
// way sha256sum writes it.
func ChecksumOf(ctx context.Context, url, name string) (string, error) {
	body, err := open(ctx, url)
	// Hand back a checksum list out of reach
	if err != nil {
		return "", err
	}
	defer body.Close()
	sc := bufio.NewScanner(body)
	// Look at every line of the list
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		// Take the line that names the file
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == name {
			return fields[0], nil
		}
	}
	return "", errors.Join(fmt.Errorf("%s names no checksum for %s", url, name), sc.Err())
}

// open starts a download, turning away an answer other than the file itself.
func open(ctx context.Context, url string) (io.ReadCloser, error) {
	body, _, err := sized(ctx, url)
	return body, err
}

// sized opens a URL for reading, and hands back the size its server names, or -1 where it names none.
func sized(ctx context.Context, url string) (io.ReadCloser, int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	// Hand back a request that fails to build
	if err != nil {
		return nil, 0, err
	}
	resp, err := client.Do(req)
	// Hand back a download out of reach
	if err != nil {
		return nil, 0, err
	}
	// Turn away a download the server lacks
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, 0, fmt.Errorf("download %s: %s", url, resp.Status)
	}
	return resp.Body, resp.ContentLength, nil
}

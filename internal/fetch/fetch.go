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
)

// ErrChecksum marks a download that differs from its pinned checksum.
var ErrChecksum = errors.New("differs from its pinned checksum")

// client reaches web addresses and file addresses alike, so a local file stands in for a download.
var client = func() *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.RegisterProtocol("file", http.NewFileTransport(http.Dir("/"))) //nolint:gosec // a file address reaches whichever file the user names
	return &http.Client{Transport: t}
}()

// File downloads a URL to dst and checks it against a SHA-256 checksum, writing beside dst and moving the file into
// place once it matches, so dst holds a whole and checked file or stays as it was.
func File(ctx context.Context, url, sum, dst string) error {
	body, err := open(ctx, url)
	// Hand back a download out of reach
	if err != nil {
		return err
	}
	defer body.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dst), "."+filepath.Base(dst)+".*")
	// Hand back a folder that refuses a new file
	if err != nil {
		return err
	}
	// Clean up the temporary file whenever it stays behind
	defer os.Remove(tmp.Name())
	h := sha256.New()
	// Hand back a download that breaks off part way
	if _, err := io.Copy(io.MultiWriter(tmp, h), body); err != nil {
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

// open starts a download, turning away an answer other than the file itself.
func open(ctx context.Context, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	// Hand back a request that fails to build
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	// Hand back a download out of reach
	if err != nil {
		return nil, err
	}
	// Turn away a download the server lacks
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("download %s: %s", url, resp.Status)
	}
	return resp.Body, nil
}

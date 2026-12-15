package relay

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/paths"
)

// maxSocketPath is the longest socket path every system the host may run takes: 104 bytes on macOS and the BSDs, 108
// on Linux and Windows, less the closing zero.
const maxSocketPath = 103

// socketMode lets the socket's owner alone connect, with the sticky bit that keeps it through the periodic clean-ups
// the XDG Base Directory Specification allows in the runtime folder.
const socketMode = 0o600 | os.ModeSticky

var (
	// ErrSocketInUse reports a socket another listener still serves.
	ErrSocketInUse = errors.New("socket in use")
	// ErrPathTooLong reports a socket path longer than the kernel takes.
	ErrPathTooLong = errors.New("socket path too long")
)

// Listen makes a Unix socket at a path in a folder open to its owner alone, taking the place of one a listener left
// behind, and opens it to its owner alone.
func Listen(p string) (*net.UnixListener, error) {
	// Turn away a path the kernel would cut short
	if len(p) > maxSocketPath {
		return nil, fmt.Errorf("%w: %s", ErrPathTooLong, p)
	}
	// Keep the socket's folder for its owner alone, so the socket stays out of reach before its own mode applies
	if err := paths.Private(filepath.Dir(p)); err != nil {
		return nil, err
	}
	// Clear a socket left behind, but leave one a listener still serves
	if err := clearStale(p); err != nil {
		return nil, err
	}
	var lc net.ListenConfig
	l, err := lc.Listen(context.Background(), "unix", p)
	// Hand back a socket that fails to appear
	if err != nil {
		return nil, err
	}
	ul := l.(*net.UnixListener)
	// Close a socket whose mode fails to apply
	if err := os.Chmod(p, socketMode); err != nil {
		_ = ul.Close()
		return nil, err
	}
	return ul, nil
}

// clearStale removes a socket that lacks a listener, and turns away one a listener still serves.
func clearStale(p string) error {
	// Go on when the path is free
	if _, err := os.Lstat(p); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	d := net.Dialer{Timeout: time.Second}
	c, err := d.DialContext(context.Background(), "unix", p)
	// Leave a socket that still answers to its listener
	if err == nil {
		_ = c.Close()
		return fmt.Errorf("%w: %s", ErrSocketInUse, p)
	}
	// Remove the socket that lacks a listener
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

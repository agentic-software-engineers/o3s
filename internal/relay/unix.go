//go:build unix

package relay

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// maxSocketPath is the longest socket path every Unix the host may run takes: 104 bytes on macOS and the BSDs, 108 on
// Linux, less the closing zero.
const maxSocketPath = 103

// socketMode lets the socket's owner and group alone connect.
const socketMode = 0o660

// defaultWait is how long a connection into a VM waits for the VM's vsock device to take it when the transport leaves
// the time empty.
const defaultWait = 5 * time.Second

// maxAnswer is the longest answer a VM's vsock device gives a connection it takes.
const maxAnswer = 32

// defaultPoll is how often a listener checks that its socket is still in place when the transport leaves the interval
// empty.
const defaultPoll = 200 * time.Millisecond

var (
	// ErrSocketInUse reports a socket another listener still serves.
	ErrSocketInUse = errors.New("socket in use")
	// ErrPathTooLong reports a socket path longer than the kernel takes.
	ErrPathTooLong = errors.New("socket path too long")
	// ErrClosedPort reports a port in the VM that is yet to be served.
	ErrClosedPort = errors.New("the VM is yet to serve this port")
)

// Unix is a transport over Unix sockets in one folder the host and the cage share, one socket for each service.
type Unix struct {
	// Dir is the folder that holds the sockets.
	Dir string
	// Poll is how often a listener checks that its socket is still in place.
	Poll time.Duration
}

// Path is where the service's socket lives.
func (u Unix) Path(s Service) string {
	return filepath.Join(u.Dir, SocketName(s))
}

// Listen makes the service's socket, taking the place of one a listener left behind, and watches it so the listener
// ends when the socket goes.
func (u Unix) Listen(s Service) (net.Listener, error) {
	return sockets{path: u.Path, poll: u.Poll}.Listen(s)
}

// Dial connects to the service's socket, as the cage does.
func (u Unix) Dial(ctx context.Context, s Service) (net.Conn, error) {
	return sockets{path: u.Path, poll: u.Poll}.Dial(ctx, s)
}

// VsockHost is a transport over the Unix sockets on which the host takes a VM's vsock connections, one socket for
// each service's vsock port, beside the socket the VM's vsock device reaches the host by.
type VsockHost struct {
	// Socket is the socket the VM's vsock device reaches the host by.
	Socket string
	// Poll is how often a listener checks that its socket is still in place.
	Poll time.Duration
	// Wait is how long a connection into the VM waits for the vsock device to take it.
	Wait time.Duration
}

// Path is where the service's socket lives, the VM's socket followed by the service's vsock port.
func (v VsockHost) Path(s Service) string {
	return v.portPath(vsockPorts[s])
}

// portPath is where the host serves a vsock port, the VM's socket followed by the port.
func (v VsockHost) portPath(port uint32) string {
	return fmt.Sprintf("%s_%d", v.Socket, port)
}

// Listen makes the service's socket, taking the place of one a listener left behind, and watches it so the listener
// ends when the socket goes.
func (v VsockHost) Listen(s Service) (net.Listener, error) {
	return sockets{path: v.Path, poll: v.Poll}.Listen(s)
}

// Dial connects to the service's socket, as the VM's vsock device does for the cage.
func (v VsockHost) Dial(ctx context.Context, s Service) (net.Conn, error) {
	return sockets{path: v.Path, poll: v.Poll}.Dial(ctx, s)
}

// Connect opens a connection to a port in the VM through the VM's vsock device, which takes a request for the port and
// answers once the guest accepts. The answer is read up to its end alone, so the guest's first bytes stay on the
// connection.
func (v VsockHost) Connect(ctx context.Context, port uint32) (net.Conn, error) {
	var d net.Dialer
	c, err := d.DialContext(ctx, "unix", v.Socket)
	// Hand back a vsock device out of reach
	if err != nil {
		return nil, err
	}
	wait := v.Wait
	// Fall back to the default time when the time is empty
	if wait <= 0 {
		wait = defaultWait
	}
	deadline := time.Now().Add(wait)
	// Keep to the caller's own deadline where it comes first
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = c.SetDeadline(deadline)
	// End the wait at once where the caller calls it off
	stop := context.AfterFunc(ctx, func() { _ = c.SetDeadline(time.Now()) })
	answer, err := handshake(c, port)
	stop()
	// Hand back a request the device fails to take, closing its connection
	if err != nil {
		_ = c.Close()
		return nil, err
	}
	// Hand back a request the device answers in other words
	if !bytes.HasPrefix(answer, []byte("OK ")) {
		_ = c.Close()
		return nil, fmt.Errorf("the VM's vsock device answers port %d with %q", port, answer)
	}
	_ = c.SetDeadline(time.Time{})
	return c, nil
}

// handshake asks the vsock device for a port in the VM and reads its answer one byte at a time up to the line's end.
func handshake(c net.Conn, port uint32) ([]byte, error) {
	// Hand back a request that fails to send
	if _, err := fmt.Fprintf(c, "CONNECT %d\n", port); err != nil {
		return nil, err
	}
	var answer []byte
	b := make([]byte, 1)
	// Read until the answer's line ends
	for len(answer) < maxAnswer {
		_, err := c.Read(b)
		// Name a port the guest leaves unserved, which the device answers by hanging up
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("port %d: %w", port, ErrClosedPort)
		}
		// Hand back a connection that fails while it waits
		if err != nil {
			return nil, err
		}
		// Finish at the line's end
		if b[0] == '\n' {
			return answer, nil
		}
		answer = append(answer, b[0])
	}
	return answer, nil
}

// sockets is a transport over Unix sockets, each service at the path the layout gives it.
type sockets struct {
	path func(Service) string
	poll time.Duration
}

// Listen makes the service's socket, taking the place of one a listener left behind, and watches it so the listener
// ends when the socket goes.
func (u sockets) Listen(s Service) (net.Listener, error) {
	// Turn away a service outside the relay's set
	if err := known(s); err != nil {
		return nil, err
	}
	p := u.path(s)
	ul, err := listenAt(p)
	// Hand back a socket that fails to appear
	if err != nil {
		return nil, err
	}
	ul.SetUnlinkOnClose(false)
	info, err := os.Lstat(p)
	// Remove the socket when it fails to show
	if err != nil {
		_ = ul.Close()
		_ = os.Remove(p)
		return nil, err
	}
	poll := u.poll
	// Fall back to the default interval when the interval is empty
	if poll <= 0 {
		poll = defaultPoll
	}
	return watch(ul, p, info, poll), nil
}

// Dial connects to the service's socket.
func (u sockets) Dial(ctx context.Context, s Service) (net.Conn, error) {
	// Turn away a service outside the relay's set
	if err := known(s); err != nil {
		return nil, err
	}
	var d net.Dialer
	return d.DialContext(ctx, "unix", u.path(s))
}

// listenAt makes a socket at a path, taking the place of one a listener left behind, with the mode that lets its owner
// and group alone connect.
func listenAt(p string) (*net.UnixListener, error) {
	// Turn away a path the kernel would cut short
	if len(p) > maxSocketPath {
		return nil, fmt.Errorf("%w: %s", ErrPathTooLong, p)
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
	if err := lockDown(p); err != nil {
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

// lockDown gives the socket its mode, with the sticky bit that keeps it through a runtime folder's periodic clean-ups.
func lockDown(p string) error {
	return os.Chmod(p, socketMode|os.ModeSticky)
}

// watched is a listener that ends when its socket goes or another takes its place.
type watched struct {
	*net.UnixListener
	path string
	info fs.FileInfo
	done chan struct{}
	once sync.Once
}

// watch starts checking that the listener's socket stays in place.
func watch(l *net.UnixListener, p string, info fs.FileInfo, poll time.Duration) *watched {
	w := &watched{UnixListener: l, path: p, info: info, done: make(chan struct{})}
	go w.watch(poll)
	return w
}

// watch ends the listener once its socket is gone, checking at every tick until the listener closes.
func (w *watched) watch(poll time.Duration) {
	t := time.NewTicker(poll)
	defer t.Stop()
	// Check at every tick until the listener closes
	for {
		select {
		case <-w.done:
			return
		case <-t.C:
		}
		// End the listener once its socket differs from the one it made
		if !w.inPlace() {
			_ = w.UnixListener.Close()
			return
		}
	}
}

// inPlace reports whether the socket the listener made is still at its path.
func (w *watched) inPlace() bool {
	info, err := os.Lstat(w.path)
	return err == nil && os.SameFile(info, w.info)
}

// Close ends the listener and its watch, and removes its socket while it is still its own.
func (w *watched) Close() error {
	w.once.Do(func() { close(w.done) })
	err := w.UnixListener.Close()
	// Remove the socket while it is still this listener's own
	if w.inPlace() {
		_ = os.Remove(w.path)
	}
	return err
}

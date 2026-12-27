// Package relay carries the cage's connections to the services o3s runs for it on the host, over the one transport
// the cage can reach: a Unix socket for a home outside a VM, vsock for a home inside one.
package relay

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"slices"
	"sync"
	"time"
)

// Service names what a connection from the cage asks for on the host.
type Service string

// The services the host offers the cage and the VM it runs in.
const (
	// Agent carries the cage's SSH agent connections to the agent o3s serves it.
	Agent Service = "agent"
	// BuildDNS carries the name lookups of the builds that make the cage's image.
	BuildDNS Service = "build-dns"
	// BuildProxy carries the web traffic of the builds that make the cage's image to the allow-list proxy.
	BuildProxy Service = "build-proxy"
	// DNS carries the cage's name lookups.
	DNS Service = "dns"
	// Job carries the cage's calls for a host job, which the host runs and answers with the job's returns.
	Job Service = "job"
	// JobDNS carries the name lookups of a host job that runs in a VM.
	JobDNS Service = "job-dns"
	// JobProxy carries the web traffic of a host job that runs in a VM to the job's own proxy.
	JobProxy Service = "job-proxy"
	// Proxy carries the cage's web traffic to the allow-list proxy.
	Proxy Service = "proxy"
	// Ready carries a VM's word to the host that it is up.
	Ready Service = "ready"
	// SSH carries the editor's shell to the cage.
	SSH Service = "ssh"
)

// SourceHeader names, on a tunnel the cage asks the proxy for, the address of the container inside the cage that opens it.
// A tunnel the cage's own tools open carries none.
const SourceHeader = "O3s-Source"

// SocketName is the name of the socket a service listens on in a folder of sockets.
func SocketName(s Service) string {
	return string(s) + ".sock"
}

// services lists every service the relay knows.
var services = []Service{Agent, BuildDNS, BuildProxy, DNS, Job, JobDNS, JobProxy, Proxy, Ready, SSH}

var (
	// ErrUnknownService reports a service outside the relay's set.
	ErrUnknownService = errors.New("unknown service")
	// ErrServiceTaken reports a service that already has a handler.
	ErrServiceTaken = errors.New("service already has a handler")
	// ErrClosed reports a relay that has already served and stopped.
	ErrClosed = errors.New("relay stopped")
)

// Waits between attempts to listen again, growing from the first to the last.
const (
	firstWait = 50 * time.Millisecond
	lastWait  = 2 * time.Second
)

// known checks that the relay offers the service.
func known(s Service) error {
	// Turn away a service outside the relay's set
	if !slices.Contains(services, s) {
		return fmt.Errorf("%w: %q", ErrUnknownService, s)
	}
	return nil
}

// Transport listens for the services on the host's side, and each transport's own type reaches them from the cage's
// side.
type Transport interface {
	// Listen waits on the host's side for connections to one service.
	Listen(Service) (net.Listener, error)
}

// Handler serves one connection from the cage, which the relay closes once the handler returns.
type Handler func(ctx context.Context, c net.Conn)

// Relay accepts the cage's connections for each service and hands each to the service's handler.
type Relay struct {
	transport Transport

	mu        sync.Mutex
	handlers  map[Service]Handler
	started   bool
	stopping  bool
	conns     map[net.Conn]struct{}
	listening chan struct{}
}

// New makes a relay over the transport, before it handles any service.
func New(t Transport) *Relay {
	return &Relay{
		transport: t, handlers: map[Service]Handler{}, conns: map[net.Conn]struct{}{}, listening: make(chan struct{}),
	}
}

// Listening closes once Serve listens for every handled service, so a connection to any of them finds its listener.
func (r *Relay) Listening() <-chan struct{} {
	return r.listening
}

// Handle hands the service's connections to the handler.
func (r *Relay) Handle(s Service, h Handler) error {
	// Turn away a service outside the relay's set
	if err := known(s); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	// Turn away a second handler for the same service
	if _, ok := r.handlers[s]; ok {
		return fmt.Errorf("%w: %s", ErrServiceTaken, s)
	}
	r.handlers[s] = h
	return nil
}

// Forward carries the service's connections to the target the dial reaches, both ways, until both ends finish.
func (r *Relay) Forward(s Service, dial func(context.Context) (net.Conn, error)) error {
	return r.Handle(s, func(ctx context.Context, c net.Conn) {
		target, err := dial(ctx)
		// Drop the connection when its target is out of reach
		if err != nil {
			return
		}
		// Drop the target too when the relay is already stopping
		if !r.track(target) {
			_ = target.Close()
			return
		}
		defer r.untrack(target)
		defer target.Close()
		Pipe(c, target)
	})
}

// Serve listens for every handled service until the context ends, then closes what it carries and returns. A service
// that fails to listen at the start ends it with that failure.
func (r *Relay) Serve(ctx context.Context) error {
	r.mu.Lock()
	// Turn away a relay that has served already
	if r.started {
		r.mu.Unlock()
		return ErrClosed
	}
	r.started = true
	handlers := maps.Clone(r.handlers)
	r.mu.Unlock()

	listeners, err := r.listen(handlers)
	// Hand back a service that fails to listen at the start
	if err != nil {
		return err
	}
	close(r.listening)
	var wg sync.WaitGroup
	// Serve each service on its own
	for s, h := range handlers {
		wg.Go(func() { r.serve(ctx, &wg, listeners[s], s, h) })
	}
	<-ctx.Done()
	r.closeAll()
	wg.Wait()
	return nil
}

// listen opens a listener for every service, and closes the ones it opened once one fails.
func (r *Relay) listen(handlers map[Service]Handler) (map[Service]net.Listener, error) {
	listeners := make(map[Service]net.Listener, len(handlers))
	// Open each service's listener
	for s := range handlers {
		l, err := r.transport.Listen(s)
		// Close what is open and hand back the service that fails
		if err != nil {
			// Close each listener opened so far
			for _, open := range listeners {
				_ = open.Close()
			}
			return nil, fmt.Errorf("listen for %s: %w", s, err)
		}
		listeners[s] = l
	}
	return listeners, nil
}

// serve takes connections on the service's first listener, and listens again whenever a listener ends, until the
// context ends.
func (r *Relay) serve(ctx context.Context, wg *sync.WaitGroup, l net.Listener, s Service, h Handler) {
	var wait time.Duration
	// Keep the service listening until the relay stops
	for {
		// Start the waits afresh after a listener that carried a connection, or wait longer after one that stayed idle
		if r.accept(ctx, wg, l, h) {
			wait = 0
		} else {
			wait = grow(wait)
		}
		// Stop when the relay stops while waiting
		if !pause(ctx, wait) {
			return
		}
		l = r.relisten(ctx, s, wait)
		// Stop when the relay stops before the service listens again
		if l == nil {
			return
		}
	}
}

// relisten opens the service's listener again, waiting a growing while after each failure, and hands back nil once the
// context ends first.
func (r *Relay) relisten(ctx context.Context, s Service, wait time.Duration) net.Listener {
	// Try again until the service listens or the relay stops
	for {
		l, err := r.transport.Listen(s)
		// Hand back the listener once the service listens
		if err == nil {
			return l
		}
		wait = grow(wait)
		// Stop when the relay stops while waiting
		if !pause(ctx, wait) {
			return nil
		}
	}
}

// accept hands every connection the listener takes to the handler until the listener ends, and reports whether it
// took any.
func (r *Relay) accept(ctx context.Context, wg *sync.WaitGroup, l net.Listener, h Handler) bool {
	stop := context.AfterFunc(ctx, func() { _ = l.Close() })
	defer stop()
	defer l.Close()
	took := false
	// Take connections until the listener ends
	for {
		c, err := l.Accept()
		// Hand control back once the listener ends
		if err != nil {
			return took
		}
		took = true
		// Turn the connection away when the relay is already stopping
		if !r.track(c) {
			_ = c.Close()
			return took
		}
		wg.Go(func() {
			defer r.untrack(c)
			defer c.Close()
			h(ctx, c)
		})
	}
}

// track records an open connection so a stop can close it, and refuses it once the relay is stopping.
func (r *Relay) track(c net.Conn) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	// Refuse new connections once the relay stops
	if r.stopping {
		return false
	}
	r.conns[c] = struct{}{}
	return true
}

// untrack forgets a connection that has closed.
func (r *Relay) untrack(c net.Conn) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.conns, c)
}

// closeAll closes every connection the relay carries, so their handlers return.
func (r *Relay) closeAll() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopping = true
	// Close each open connection
	for c := range r.conns {
		_ = c.Close()
	}
}

// grow lengthens a wait, from the first wait up to the last.
func grow(wait time.Duration) time.Duration {
	return min(max(2*wait, firstWait), lastWait)
}

// pause waits for the given while and reports false when the context ends first.
func pause(ctx context.Context, wait time.Duration) bool {
	// Go on at once when the wait is zero
	if wait == 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	// Wait for the timer, or for the context to end first
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// closeWriter is a connection that can end its writing side alone.
type closeWriter interface {
	CloseWrite() error
}

// Pipe carries bytes both ways between two connections until both directions end, passing each end on as a half-close.
func Pipe(a, b net.Conn) {
	var wg sync.WaitGroup
	wg.Go(func() { copyHalf(b, a) })
	wg.Go(func() { copyHalf(a, b) })
	wg.Wait()
}

// copyHalf copies one direction to its end, then ends the writing side, or the whole connection where it fails to end
// one side alone.
func copyHalf(dst, src net.Conn) {
	_, _ = io.Copy(dst, src)
	// Pass the end on as a half-close where the connection allows it
	if cw, ok := dst.(closeWriter); ok {
		_ = cw.CloseWrite()
		return
	}
	_ = dst.Close()
}

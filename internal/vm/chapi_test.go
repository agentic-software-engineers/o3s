//go:build linux

package vm

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// fakeHypervisor answers the hypervisor's API on a Unix socket, each path with the status and body the test gives it,
// and notes every request it takes.
type fakeHypervisor struct {
	mu       sync.Mutex
	answers  map[string]answer
	requests []string
	// onRequest runs after every request the fake answers, where the test sets it.
	onRequest func()
}

// answer is what the fake hypervisor answers a request with.
type answer struct {
	status int
	body   string
}

// serveHypervisor raises a fake hypervisor on a socket, with its answers by method and path, for as long as the test
// runs.
func serveHypervisor(t *testing.T, socket string, answers map[string]answer) *fakeHypervisor {
	t.Helper()
	f := &fakeHypervisor{answers: answers}
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "unix", socket)
	// Stop when the socket fails to appear
	if err != nil {
		t.Fatalf("Setup: Listen(%s) = %v", socket, err)
	}
	srv := httptest.NewUnstartedServer(f)
	srv.Listener = l
	srv.Start()
	t.Cleanup(srv.Close)
	return f
}

// ServeHTTP notes a request and answers it as the test asked, a path the test leaves out as missing.
func (f *fakeHypervisor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := r.Method + " " + r.URL.Path
	f.requests = append(f.requests, key)
	a, ok := f.answers[key]
	// Answer a path the test leaves out as one the hypervisor lacks
	if !ok {
		a = answer{status: http.StatusNotFound}
	}
	w.WriteHeader(a.status)
	_, _ = w.Write([]byte(a.body))
	// Act on the request where the test asks for it
	if f.onRequest != nil {
		f.onRequest()
	}
}

// taken hands back the requests the fake hypervisor took so far.
func (f *fakeHypervisor) taken() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.requests...)
}

// A hypervisor that answers its ping reads as up.
func TestAPIPingReachesTheHypervisor(t *testing.T) {
	socket := filepath.Join(t.TempDir(), apiSocket)
	serveHypervisor(t, socket, map[string]answer{"GET /api/v1/vmm.ping": {http.StatusOK, `{"version":"v1"}`}})

	err := newAPI(socket).ping(t.Context())

	// Require the ping to succeed
	if err != nil {
		t.Errorf("ping() = %v, want nil", err)
	}
}

// The VM's state reads as the hypervisor names it.
func TestAPIStateReadsTheVMsState(t *testing.T) {
	socket := filepath.Join(t.TempDir(), apiSocket)
	serveHypervisor(t, socket, map[string]answer{"GET /api/v1/vm.info": {http.StatusOK, `{"state":"Running","memory_actual_size":1}`}})

	got, err := newAPI(socket).state(t.Context())

	// Require the state the hypervisor names
	if err != nil || got != "Running" {
		t.Errorf("state() = %q, %v, want Running", got, err)
	}
}

// The power button and the hypervisor's shutdown reach the hypervisor, each taken with an empty answer.
func TestAPIPowerButtonAndShutdownReachTheHypervisor(t *testing.T) {
	socket := filepath.Join(t.TempDir(), apiSocket)
	f := serveHypervisor(t, socket, map[string]answer{
		"PUT /api/v1/vm.power-button": {status: http.StatusNoContent},
		"PUT /api/v1/vmm.shutdown":    {status: http.StatusNoContent},
	})
	a := newAPI(socket)

	errs := []error{a.powerButton(t.Context()), a.shutdown(t.Context())}

	// Require both requests to succeed, in order
	if diff := cmp.Diff([]string{"PUT /api/v1/vm.power-button", "PUT /api/v1/vmm.shutdown"}, f.taken()); errors.Join(errs...) != nil || diff != "" {
		t.Errorf("powerButton(), shutdown() = %v (-want +got):\n%s", errs, diff)
	}
}

// A request the hypervisor turns away, for a VM it lacks or one in the wrong state, comes back as a refusal.
func TestAPIReportsARefusal(t *testing.T) {
	socket := filepath.Join(t.TempDir(), apiSocket)
	serveHypervisor(t, socket, map[string]answer{"PUT /api/v1/vmm.shutdown": {http.StatusConflict, "busy"}})
	a := newAPI(socket)

	_, missing := a.state(t.Context())
	conflict := a.shutdown(t.Context())

	// Require both to come back as refusals
	if !errors.Is(missing, errRefused) || !errors.Is(conflict, errRefused) {
		t.Errorf("state(), shutdown() = %v, %v, want errRefused", missing, conflict)
	}
}

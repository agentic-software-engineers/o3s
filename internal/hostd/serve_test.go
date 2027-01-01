//go:build unix

package hostd_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/access"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/host"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/jobcall"
	"github.com/agentic-software-engineers/o3s/internal/oom"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
)

// running serves the home at the place until the test ends, and hands back the channel Serve's result arrives on.
func running(t *testing.T, p hostd.Place) <-chan error {
	t.Helper()
	t.Setenv("O3S_SECRETS_DIR", sockettest.Dir(t))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- hostd.Serve(ctx, p, hostd.ServeOptions{Version: fixture.Version, Log: slog.New(slog.DiscardHandler)})
	}()
	t.Cleanup(cancel)
	return done
}

// keyTime is how long a host process may take to make the proxy's CA key before it answers.
const keyTime = time.Minute

// answering waits for the control socket at the place to answer.
func answering(t *testing.T, p hostd.Place) hostd.Info {
	t.Helper()
	return answeringWithin(t, p, 5*time.Second)
}

// answeringWithin waits up to the time given for the control socket at the place to answer.
func answeringWithin(t *testing.T, p hostd.Place, wait time.Duration) hostd.Info {
	t.Helper()
	deadline := time.Now().Add(wait)
	// Ask again until the process answers or the time runs out
	for {
		info, err := hostd.GetInfo(t.Context(), p.Control())
		// Hand back the first answer
		if err == nil {
			return info
		}
		// Stop once the process has had time enough to answer
		if time.Now().After(deadline) {
			t.Fatalf("Setup: GetInfo = %v, want an answer", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// The process answers with the access of the home's allowlist as it stands, a host written after the start among it.
func TestServeAnswersWithTheLiveAccess(t *testing.T) {
	p := aPlace(t)
	running(t, p)
	_ = answering(t, p)
	c := config.New()
	// Stop when the host fails to go in
	if _, err := c.Allow(config.Change{Name: fixture.Host, Ports: []int{fixture.Port}}); err != nil {
		t.Fatalf("Setup: Allow = %v", err)
	}
	// Stop when the allowlist stays unwritten
	if err := c.Save(p.Home); err != nil {
		t.Fatalf("Setup: Save = %v", err)
	}

	got, err := hostd.GetAccess(t.Context(), p.Control())

	want := access.Reach{Phase: config.Run, Host: fixture.Host, Ports: []int{fixture.Port}, NeededBy: []string{"user"}}
	// Require the host just written, whole
	if err != nil || len(got.Reach) == 0 || !cmp.Equal(want, got.Reach[0]) {
		t.Errorf("GetAccess = %v, %v, want %v first", got, err, want)
	}
}

// A second process for a home that one already serves is turned away.
func TestServeHoldsTheHomeForOneProcess(t *testing.T) {
	p := aPlace(t)
	running(t, p)
	_ = answering(t, p)

	err := hostd.Serve(t.Context(), p, hostd.ServeOptions{Version: fixture.Version, Log: slog.New(slog.DiscardHandler)})

	// Require the second process refused
	if !errors.Is(err, hostd.ErrHeld) {
		t.Errorf("second Serve = %v, want ErrHeld", err)
	}
}

// A shutdown ends the process cleanly and leaves its control socket gone and its home free.
func TestServeStopsOnAShutdown(t *testing.T) {
	p := aPlace(t)
	done := running(t, p)
	info := answering(t, p)

	_ = hostd.Shutdown(t.Context(), p.Control())

	// Require a clean stop
	select {
	case err := <-done:
		// Report a stop that claims a failure
		if err != nil {
			t.Errorf("Serve after shutdown = %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve keeps running after its shutdown")
	}
	_, statErr := os.Stat(p.Control())
	lock, lockErr := hostd.TryLock(p.Lock(), os.Getpid())
	// Require the socket gone and the home free
	if !errors.Is(statErr, os.ErrNotExist) || lockErr != nil || info.PID != os.Getpid() {
		t.Errorf("after shutdown: socket %v, lock %v, served pid %d, want gone, free and %d", statErr, lockErr, info.PID, os.Getpid())
	}
	// Let go of the test's own hold
	if lock != nil {
		_ = lock.Release()
	}
}

// A home in its VM is served on the sockets its VM's vsock device reaches the host by, the proxy answering there from
// the moment its process answers.
func TestServeTakesTheVMsConnectionsOverVsock(t *testing.T) {
	p, v := aVMPlace(t)
	running(t, p)
	_ = answering(t, p)

	var d net.Dialer
	c, err := d.DialContext(t.Context(), "unix", v.Path(relay.Proxy))
	// Stop when the proxy's vsock socket stays shut
	if err != nil {
		t.Fatalf("dial %s = %v", v.Path(relay.Proxy), err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = fmt.Fprintf(c, "CONNECT %s:%d HTTP/1.1\r\nHost: %s:%d\r\n\r\n", fixture.Host, fixture.Port, fixture.Host, fixture.Port)
	status, err := bufio.NewReader(c).ReadString('\n')
	_, dnsErr := os.Stat(v.Path(relay.DNS))
	_, buildProxyErr := os.Stat(v.Path(relay.BuildProxy))
	_, buildDNSErr := os.Stat(v.Path(relay.BuildDNS))
	_, jobErr := os.Stat(v.Path(relay.Job))

	// Require the proxy to answer, refusing a host the home leaves unlisted
	if err != nil || !strings.Contains(status, "403") {
		t.Errorf("proxy over vsock answered %q, %v, want a 403", status, err)
	}
	// Require the dns, the jobs and the builds' proxy and dns to listen beside it
	if dnsErr != nil || jobErr != nil || buildProxyErr != nil || buildDNSErr != nil {
		t.Errorf("dns, job, build proxy and build dns vsock sockets = %v, %v, %v, %v, want them in place", dnsErr, jobErr, buildProxyErr, buildDNSErr)
	}
}

// A home on this machine answers the cage's job calls on the cage's job socket from the moment its process answers,
// turning away a job its settings lack by name.
func TestServeAnswersTheCagesJobCalls(t *testing.T) {
	p := aPlace(t)
	p.Home = t.TempDir()
	c := config.New()
	// Stop on settings that fail to write
	if err := c.Save(p.Home); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	running(t, p)
	_ = answering(t, p)
	conn, err := relay.Unix{Dir: p.Cage}.Dial(t.Context(), relay.Job)
	// Stop when the job socket stays shut
	if err != nil {
		t.Fatalf("dial the job socket = %v", err)
	}
	defer conn.Close()
	root, _ := os.OpenRoot(t.TempDir())
	defer root.Close()

	_, err = jobcall.Call(t.Context(), conn, jobcall.Ask{Job: fixture.AbsentName, Project: fixture.GitHost + "/" + fixture.Repo, Commit: fixture.Commit}, strings.NewReader(""), io.Discard, root)

	// Require the call turned away for the job the home lacks
	if err == nil || !strings.Contains(err.Error(), config.ErrUnknownJob.Error()) {
		t.Errorf("Call(%s) = %v, want the unknown job named", fixture.AbsentName, err)
	}
}

// A home on this machine serves its builds on sockets of their own, apart from the cage's, from the moment its process
// answers.
func TestServeListensForTheBuilds(t *testing.T) {
	p := aPlace(t)
	running(t, p)
	_ = answering(t, p)
	build := relay.Unix{Dir: p.Build}

	_, proxyErr := os.Stat(build.Path(relay.BuildProxy))
	_, dnsErr := os.Stat(build.Path(relay.BuildDNS))

	// Require both sockets in place once the process answers
	if proxyErr != nil || dnsErr != nil {
		t.Errorf("build sockets = %v, %v, want both in %s", proxyErr, dnsErr, p.Build)
	}
}

// lockedBuffer is a log that a test reads while the process writes to it.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

// Write adds to the log.
func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

// String reads the log so far.
func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// The process logs each out-of-memory kill its watch reports as a warning.
func TestServeLogsEachOutOfMemoryKill(t *testing.T) {
	p := aPlace(t)
	t.Setenv("O3S_SECRETS_DIR", sockettest.Dir(t))
	var log lockedBuffer
	watch := func(ctx context.Context, report func(oom.Kill)) error {
		report(oom.Kill{Cgroup: "system.slice", Cause: oom.Elsewhere, Count: 1})
		<-ctx.Done()
		return nil
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	t.Cleanup(func() {
		cancel()
		<-done
	})

	go func() {
		defer close(done)
		_ = hostd.Serve(ctx, p, hostd.ServeOptions{Version: fixture.Version, Log: slog.New(slog.NewJSONHandler(&log, nil)), OOM: watch})
	}()
	_ = answering(t, p)
	deadline := time.Now().Add(5 * time.Second)
	// Read the log until the warning shows or the time runs out
	for !strings.Contains(log.String(), `"level":"WARN"`) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}

	want := `"level":"WARN","msg":"out-of-memory kill outside the cage","cgroup":"system.slice","cause":"elsewhere","processes":1`
	// Require the kill's warning in the log
	if got := log.String(); !strings.Contains(got, want) {
		t.Errorf("log = %s, want a line with %s", got, want)
	}
}

// The host process of a home in its VM pushes the home's files into the VM as it starts, and again once they change.
func TestServePushesTheHomesFilesAtTheStartAndOnAChange(t *testing.T) {
	p, _ := aVMPlace(t)
	t.Setenv("O3S_SECRETS_DIR", sockettest.Dir(t))
	pushes := make(chan struct{}, 8)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() {
		_ = hostd.Serve(ctx, p, hostd.ServeOptions{
			Version: fixture.Version, Log: slog.New(slog.DiscardHandler),
			Push: func(context.Context) error { pushes <- struct{}{}; return nil },
		})
	}()
	_ = answering(t, p)
	started := pushedIn(pushes)

	err := os.WriteFile(filepath.Join(p.Home, "o3s.json"), []byte("{}"), 0o600)

	// Require a push at the start and one once the change settles
	if changed := pushedIn(pushes); !started || err != nil || !changed {
		t.Errorf("push at the start %v, WriteFile() = %v, push after it %v, want both pushes", started, err, changed)
	}
}

// pushedIn waits for a push and reports whether one came in time.
func pushedIn(pushes <-chan struct{}) bool {
	// Take the next push, or give up once the wait runs out
	select {
	case <-pushes:
		return true
	case <-time.After(5 * time.Second):
		return false
	}
}

// A home whose machine lacks the proxy's CA gets one as its host process starts, which the proxy loads before it
// answers, as a home moved from the browser arrives without one.
func TestServeMakesTheProxysCAWhereTheMachineLacksIt(t *testing.T) {
	p := aPlace(t)
	t.Setenv("O3S_SECRETS_DIR", sockettest.Dir(t))
	// Stop when the machine keeps its CA
	if err := os.RemoveAll(paths.Proxy()); err != nil {
		t.Fatalf("Setup: RemoveAll = %v", err)
	}
	var log lockedBuffer
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	t.Cleanup(func() {
		cancel()
		<-done
	})

	go func() {
		defer close(done)
		_ = hostd.Serve(ctx, p, hostd.ServeOptions{Version: fixture.Version, Log: slog.New(slog.NewJSONHandler(&log, nil))})
	}()
	_ = answeringWithin(t, p, keyTime)

	_, err := tls.LoadX509KeyPair(host.CAFile(paths.Proxy()), host.CAFile(paths.Proxy()))
	// Require a CA the proxy reads, and a proxy that loaded it
	if err != nil || strings.Contains(log.String(), "CA unreadable") {
		t.Errorf("CA = %v, log = %s, want a CA the proxy loaded", err, log.String())
	}
}

// The host process of a home in its VM pushes the proxy's certificate it made, where the machine lacked a CA, from its
// first push on, as every push hands the VM the certificate.
func TestServePushesOnlyOnceTheProxysCAStands(t *testing.T) {
	p, _ := aVMPlace(t)
	t.Setenv("O3S_SECRETS_DIR", sockettest.Dir(t))
	// Stop when the machine keeps its CA
	if err := os.RemoveAll(paths.Proxy()); err != nil {
		t.Fatalf("Setup: RemoveAll = %v", err)
	}
	certs := make(chan error, 8)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() {
		_ = hostd.Serve(ctx, p, hostd.ServeOptions{
			Version: fixture.Version, Log: slog.New(slog.DiscardHandler),
			Push: func(context.Context) error {
				_, err := os.Stat(host.CertFile(paths.Proxy()))
				certs <- err
				return nil
			},
		})
	}()

	_ = answeringWithin(t, p, keyTime)

	// Require the certificate in place at the first push
	select {
	case err := <-certs:
		// Name a push that came before the certificate
		if err != nil {
			t.Errorf("first push found the certificate %v, want it in place", err)
		}
	case <-time.After(keyTime):
		t.Error("no push came")
	}
}

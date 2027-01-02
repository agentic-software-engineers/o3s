package hostd

import (
	"context"
	"errors"
	"io"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/access"
	"github.com/agentic-software-engineers/o3s/internal/approval"
	"github.com/agentic-software-engineers/o3s/internal/audit"
	"github.com/agentic-software-engineers/o3s/internal/blocked"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/homeview"
	"github.com/agentic-software-engineers/o3s/internal/host"
	"github.com/agentic-software-engineers/o3s/internal/job"
	"github.com/agentic-software-engineers/o3s/internal/oom"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
	"github.com/agentic-software-engineers/o3s/internal/service"
	"github.com/agentic-software-engineers/o3s/internal/sshagent"
)

// ServeOptions are what the host process runs with.
type ServeOptions struct {
	// Version is the o3s version the process reports.
	Version string
	// Log takes the process's log lines.
	Log *slog.Logger
	// Audit takes every decision as an OCSF event while the home's settings ask for it.
	Audit io.Writer
	// OOM watches the out-of-memory kills of the system the process runs in, each one a warning in the log, where the
	// options name it.
	OOM func(ctx context.Context, report func(oom.Kill)) error
	// Push fills the home's VM from the home's files, which the process does once they change and when asked, where the
	// options name it.
	Push func(ctx context.Context) error
	// Boot names the machine's current boot, and is empty on a system whose homes start at the user's login alone.
	Boot string
	// Start brings the home up, which the process does once every socket listens, on its first start since the machine
	// booted, where the options name it.
	Start func(ctx context.Context) error
	// Jobs is the Docker the home's host jobs run on, and the home runs no host jobs while it is empty.
	Jobs job.Transport
}

// pushTiming paces the process's pushes: the home's files stay unchanged for a moment before a push, so a burst of
// writes makes one push, and a push that fails, as into a VM that is down, is tried again within half a minute.
var pushTiming = homeview.Timing{Settle: 200 * time.Millisecond, Retry: time.Second, MaxRetry: 30 * time.Second}

// Serve runs the home's host process until the context ends or a shutdown arrives: it holds the home, makes the proxy's
// CA where the machine lacks one, as on the first start of a home moved from the browser, serves the cage's
// connections from the home's files, keeps the list of the bound secrets that hold a value in the home's folder, pushes
// those files into the home's VM on every change where the options ask for it, and answers on the control socket once
// every socket of the cage and the builds listens. Its first start since the machine booted brings the home up then,
// where the options ask for it. It holds the home's approval queue, whose every answer lands in the audit beside the
// service's decisions, and serves the cage its SSH agent, which relays to the user's agents the service manager names
// and the user's shells report. The standard log's lines reach its logger as debug lines.
func Serve(ctx context.Context, p Place, o ServeOptions) error {
	lock, err := TryLock(p.Lock(), os.Getpid())
	// Turn away a second process for the home
	if err != nil {
		return err
	}
	defer func() { _ = lock.Release() }()
	log.SetFlags(0)
	log.SetOutput(debugLines(o.Log))
	made, err := host.CA(paths.Proxy(), paths.ProxyCert())
	// Hand back a CA that fails to appear, which the proxy and the cage need before the first connection
	if err != nil {
		return err
	}
	// Name a CA the process made, for a home whose machine lacked one
	if made {
		o.Log.Info("made the proxy's CA", "dir", paths.Proxy())
	}
	t, err := cageTransport(p)
	// Hand back a system the cage's transport awaits
	if err != nil {
		return err
	}
	build, err := buildTransport(p)
	// Hand back a system the builds' transport awaits
	if err != nil {
		return err
	}
	secretsFile, err := secrets.Path()
	// Hand back a secrets file whose place stays unknown
	if err != nil {
		return err
	}
	key, err := host.MarkerKey(p.MarkerKey())
	// Hand back a key that fails to read or to appear, which every secret's marker derives from
	if err != nil {
		return err
	}
	refused, err := blocked.Open(p.Blocked(), time.Now)
	// Note a record of refused names that fails to read, which starts anew
	if err != nil {
		o.Log.Error("blocked names unreadable", "err", err)
	}
	// Write the refused names that wait for their write once the service ends
	defer func() {
		// Note a record that fails to write in the log
		if err := refused.Close(); err != nil {
			o.Log.Error("blocked names unwritable", "err", err)
		}
	}()
	var wg sync.WaitGroup
	defer wg.Wait()
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	files := service.Files{Config: filepath.Join(p.Home, config.File), Secrets: secretsFile, Grants: p.Grants(), Scopes: p.Scopes(), Rights: p.Rights()}
	live := service.NewLive(files, o.Log)
	rec := audit.New(audit.Options{Log: o.Log, File: o.Audit, OCSF: live.OCSF, Version: o.Version, Refused: refused.Note})
	queue := approval.New(approval.Options{Answered: rec.Approval})
	keys := Keys{Bound: live.Keys, Agents: sshagent.NewAgents(os.Getenv("SSH_AUTH_SOCK")), Windows: sshagent.NewWindows(nil)}
	signer := sshagent.New(ctx, sshagent.Options{Keys: live.Keys, Agents: keys.Agents, Windows: keys.Windows, Asker: queue, Audit: rec})
	controls := Controls{
		Stop:      stop,
		Approvals: queue,
		Keys:      &keys,
		Access:    func() access.Access { return live.Access(time.Now()) },
		Refused:   refused.Since,
	}
	// List the secrets that hold a value beside the allowlist before the cage's sockets listen, and keep it current
	list := listFilled(p.Home, secretsFile, key, o.Log)
	wg.Go(func() { list.run(ctx) })
	// Push the home's files into its VM on every change and when asked, where the options ask for it
	if o.Push != nil {
		watch, err := homeview.NewWatch(p.Home)
		// Hand back a home whose files fail to come under watch
		if err != nil {
			return err
		}
		wg.Go(func() { _ = watch.Run(ctx, pushTiming, o.Push, o.Log) })
		controls.Push = watch.Push
	}
	listening := make(chan struct{})
	served := make(chan error, 1)
	go func() {
		served <- service.Serve(ctx, service.Options{
			Live:      live,
			CA:        host.CAFile(paths.Proxy()),
			MarkerKey: key,
			Transport: t,
			Build:     build,
			Log:       o.Log,
			Audit:     rec,
			Agent:     signer.Handle,
			Job:       jobs(p, key, o.Jobs, controls.Approvals, rec, o.Log),
			Listening: func() { close(listening) },
		})
	}()
	// Answer on the control socket once the service listens, or hand back a service that ends first
	select {
	case <-listening:
	case err := <-served:
		return err
	}
	l, err := relay.Listen(p.Control())
	// Hand back a control socket that fails to listen, once the service has stopped
	if err != nil {
		stop()
		return errors.Join(err, <-served)
	}
	defer os.Remove(p.Control())
	// Name the current boot before the control socket answers, so an answer marks the boot as taken
	first := firstInBoot(p.Boot(), o.Boot)
	info := Info{Version: o.Version, PID: os.Getpid(), Home: p.Home}
	wg.Go(func() { _ = ServeControl(ctx, l, info, controls, o.Log) })
	// Log the system's out-of-memory kills while the process runs, where the options ask for it
	if o.OOM != nil {
		wg.Go(func() { watchOOM(ctx, o.OOM, o.Log) })
	}
	// Bring the home up on the process's first start since the machine booted, where the options ask for it
	if first && o.Start != nil {
		wg.Go(func() { startAtBoot(ctx, o.Start, o.Log) })
	}
	o.Log.Info("serving", "home", p.Home, "sockets", p.Sockets, "version", o.Version)
	err = <-served
	stop()
	return err
}

// watchOOM logs each out-of-memory kill the watch reports until the context ends, and logs a watch that ends early.
func watchOOM(ctx context.Context, watch func(context.Context, func(oom.Kill)) error, log *slog.Logger) {
	err := watch(ctx, oom.Log(log))
	// Log a watch that ends while the process runs
	if err != nil && ctx.Err() == nil {
		log.Error("out-of-memory watch ended", "err", err)
	}
}

// buildTransport is what carries the connections of the cage's builds to the process: the place's own transport where
// it names one, and the sockets in the builds' folder otherwise.
func buildTransport(p Place) (relay.Transport, error) {
	// Take the transport the place names
	if p.Transport != nil {
		return p.Transport, nil
	}
	return transport(p.Build)
}

// cageTransport is what carries the cage's connections to the process: the place's own transport where it names one,
// and the sockets in the cage's folder otherwise.
func cageTransport(p Place) (relay.Transport, error) {
	// Take the transport the place names
	if p.Transport != nil {
		return p.Transport, nil
	}
	return transport(p.Cage)
}

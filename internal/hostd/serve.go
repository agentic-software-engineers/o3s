package hostd

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/host"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
	"github.com/agentic-software-engineers/o3s/internal/service"
)

// ServeOptions are what the host process runs with.
type ServeOptions struct {
	// Version is the o3s version the process reports.
	Version string
	// Log takes the process's log lines.
	Log *slog.Logger
	// Audit takes every decision as an OCSF event while the home's settings ask for it.
	Audit io.Writer
}

// Serve runs the home's host process until the context ends or a shutdown arrives: it holds the home, serves the cage's
// connections from the home's files, and answers on the control socket once every socket of the cage and the builds
// listens.
func Serve(ctx context.Context, p Place, o ServeOptions) error {
	lock, err := TryLock(p.Lock())
	// Turn away a second process for the home
	if err != nil {
		return err
	}
	defer func() { _ = lock.Release() }()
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
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	listening := make(chan struct{})
	served := make(chan error, 1)
	go func() {
		served <- service.Serve(ctx, service.Options{
			Files:     service.Files{Config: filepath.Join(p.Home, config.File), Secrets: secretsFile},
			CA:        host.CAFile(paths.Proxy()),
			Marker:    host.Marker(p.Home),
			Transport: t,
			Build:     build,
			Log:       o.Log,
			Audit:     o.Audit,
			Version:   o.Version,
			Listening: func() { close(listening) },
		})
	}()
	// Answer on the control socket once the service listens, or hand back a service that ends first
	select {
	case <-listening:
	case err := <-served:
		return err
	}
	l, err := ListenControl(ctx, p.Control())
	// Hand back a control socket that fails to listen, once the service has stopped
	if err != nil {
		stop()
		return errors.Join(err, <-served)
	}
	defer os.Remove(p.Control())
	var wg sync.WaitGroup
	defer wg.Wait()
	info := Info{Version: o.Version, PID: os.Getpid(), Home: p.Home}
	wg.Go(func() { _ = ServeControl(ctx, l, info, stop, o.Log) })
	o.Log.Info("serving", "home", p.Home, "sockets", p.Sockets, "version", o.Version)
	err = <-served
	stop()
	return err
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

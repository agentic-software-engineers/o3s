package hostd

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/access"
	"github.com/agentic-software-engineers/o3s/internal/approval"
	"github.com/agentic-software-engineers/o3s/internal/blocked"
)

// versionHeader carries the process's version on every control answer.
const versionHeader = "O3s-Version"

// headerTimeout bounds how long the control socket waits for a request's header.
const headerTimeout = 10 * time.Second

// shutdownGrace bounds how long the control socket lets the answers under way finish once the process stops.
const shutdownGrace = 5 * time.Second

// ErrNoPush reports a host process that pushes no files, as for a home on this machine.
var ErrNoPush = errors.New("the host process pushes no files for this home")

// Info is what a running host process says about itself.
type Info struct {
	// Version is the o3s version the process runs.
	Version string `json:"version"`
	// PID is the process's own ID.
	PID int `json:"pid"`
	// Home is the folder of the home it serves.
	Home string `json:"home"`
}

// Controls are what the control socket does for the one who asks.
type Controls struct {
	// Stop ends the process.
	Stop context.CancelFunc
	// Push pushes the home's files into its VM at once, where the process pushes them.
	Push func(ctx context.Context) error
	// Approvals holds what waits for the user's answer.
	Approvals *approval.Queue
	// Keys tell about the keys the cage signs with, where the process serves the cage its agent.
	Keys *Keys
	// Access reads what the live policy lets the cage do, where the process holds the policy.
	Access func(ctx context.Context) access.Access
	// Refused hands back the names the firewall refused since a time, where the process keeps a record of them.
	Refused func(since time.Time) []blocked.Name
}

// ServeControl answers on the listener until the context ends: the info on GET /v1/info, a stop of the process on
// POST /v1/shutdown, a push of the home's files on POST /v1/push, the approval queue on GET /v1/approvals, and the
// user's answer to an entry on POST /v1/approvals/{id}/allow and /deny, the keys with their windows on GET /v1/keys, a
// window opened ahead of time on POST /v1/keys/open, a report of one of the user's agents on POST /v1/agents, what
// the live policy lets the cage do on GET /v1/access, and the names the firewall refused since a time on
// GET /v1/refused?since=.
func ServeControl(ctx context.Context, l net.Listener, info Info, c Controls, log *slog.Logger) error {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/info", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(versionHeader, info.Version)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(info)
	})
	mux.HandleFunc("POST /v1/shutdown", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(versionHeader, info.Version)
		w.WriteHeader(http.StatusAccepted)
		log.Info("shutdown asked")
		c.Stop()
	})
	mux.HandleFunc("POST /v1/push", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(versionHeader, info.Version)
		// Say so where the process pushes no files
		if c.Push == nil {
			http.Error(w, ErrNoPush.Error(), http.StatusNotFound)
			return
		}
		// Name a push that fails in its own words
		if err := c.Push(r.Context()); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	// Serve the approval queue where the process holds one
	if c.Approvals != nil {
		handleApprovals(mux, info.Version, c.Approvals)
	}
	// Serve the keys where the process serves the cage its agent
	if c.Keys != nil {
		handleKeys(mux, info.Version, *c.Keys)
	}
	// Serve the access where the process holds the policy
	if c.Access != nil {
		mux.HandleFunc("GET /v1/access", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(versionHeader, info.Version)
			writeJSON(w, c.Access(r.Context()))
		})
	}
	// Serve the names the firewall refused where the process keeps a record of them
	if c.Refused != nil {
		handleRefused(mux, info.Version, c.Refused)
	}
	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: headerTimeout,
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelDebug),
	}
	finished := make(chan struct{})
	ending := context.AfterFunc(ctx, func() {
		defer close(finished)
		grace, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownGrace)
		defer cancel()
		// Deliver every answer under way, the shutdown's own included, then close what outlasts the grace
		if err := srv.Shutdown(grace); err != nil {
			_ = srv.Close()
		}
	})
	err := srv.Serve(l)
	// Wait for the answers under way where the stop has begun
	if !ending() {
		<-finished
	}
	// Report a server that stopped once the context ended as a clean stop
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

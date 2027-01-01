package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/rogpeppe/go-internal/testscript"

	"github.com/agentic-software-engineers/o3s/internal/blocked"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// cmdRefusing stands in for the default home's host process whose firewall turns the hosts named away at every ask, as
// its record of refusals tells on the control socket, and serves until the script ends: refusing <host>...
func cmdRefusing(ts *testscript.TestScript, neg bool, args []string) {
	// Turn away a negation or a call without a host
	if neg || len(args) == 0 {
		ts.Fatalf("usage: refusing <host>...")
	}
	state := homeState(ts.Getenv("WORK"), homes.Default)
	ts.Check(os.MkdirAll(state, 0o700))
	l, err := relay.Listen(filepath.Join(state, "control.sock"))
	ts.Check(err)
	ctx, stop := context.WithCancel(context.Background())
	refused := func(time.Time) []blocked.Name {
		names := make([]blocked.Name, 0, len(args))
		// Note each host as refused just now
		for _, host := range args {
			names = append(names, blocked.Name{Name: host, Attempts: 1, LastSeen: time.Now()})
		}
		return names
	}
	info := hostd.Info{Version: fixture.Version, PID: os.Getpid(), Home: ts.Getenv("WORK")}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = hostd.ServeControl(ctx, l, info, hostd.Controls{Stop: stop, Refused: refused}, slog.New(slog.DiscardHandler))
	}()
	ts.Defer(func() {
		stop()
		<-done
	})
}

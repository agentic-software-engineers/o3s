package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/rogpeppe/go-internal/testscript"

	"github.com/agentic-software-engineers/o3s/internal/access"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/grants"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/service"
)

// cmdPolicy stands in for the default home's host process with the live policy of the script's home on its control
// socket, read from the home's files at every question, with what the features of the cage widen as $WORK/cage-metadata holds
// it, and serves until the script ends: policy
func cmdPolicy(ts *testscript.TestScript, neg bool, args []string) {
	// Turn away a negation or a call with words
	if neg || len(args) > 0 {
		ts.Fatalf("usage: policy")
	}
	work := ts.Getenv("WORK")
	state := homeState(work, homes.Default)
	ts.Check(os.MkdirAll(state, 0o700))
	live := service.NewLive(service.Files{Config: filepath.Join(work, config.File), Secrets: filepath.Join(work, "secrets.env"), Grants: filepath.Join(state, grants.File)}, slog.New(slog.DiscardHandler))
	l, err := relay.Listen(filepath.Join(state, "control.sock"))
	ts.Check(err)
	ctx, stop := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	controls := hostd.Controls{Stop: stop, Access: func(context.Context) access.Access {
		a := live.Access(time.Now())
		metadata, _ := os.ReadFile(filepath.Join(work, "cage-metadata"))
		a.Widen, _ = access.Widenings(string(metadata))
		return a
	}}
	wg.Go(func() {
		_ = hostd.ServeControl(ctx, l, hostd.Info{Version: fixture.Version, PID: os.Getpid(), Home: work}, controls, slog.New(slog.DiscardHandler))
	})
	ts.Defer(func() {
		stop()
		wg.Wait()
	})
}

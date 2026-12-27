package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/rogpeppe/go-internal/testscript"

	"github.com/agentic-software-engineers/o3s/internal/approval"
	"github.com/agentic-software-engineers/o3s/internal/audit"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/hostd"
	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// requests are the requests a script files by their word: a window to the fixture's host, a window that signs in the
// fixture's namespace, and the fixture's job.
var requests = map[string]approval.Request{
	"window":  {Window: &approval.Window{Key: fixture.Key, Destination: fixture.SSHHost}, For: time.Hour},
	"signing": {Window: &approval.Window{Key: fixture.Key, Namespace: fixture.Namespace}, For: time.Hour},
	"job": {
		Job: &approval.Job{Name: fixture.Job, Step: approval.StepPlan, Project: fixture.GitHost + "/" + fixture.Repo, Policy: json.RawMessage(`{"name":"` + fixture.Job + `"}`), Commit: fixture.Commit, PlanHash: fixture.PlanHash},
		For: 10 * time.Minute,
	},
}

// cmdApprovals stands in for the default home's host process with an approval queue on its control socket, whose
// answers land in the home's host.log as the process logs them. It files the requests the words name in their order,
// each by a producer of its own that writes the answer it hears to $WORK/answers.log, and serves until the script
// ends: approvals window|signing|job...
func cmdApprovals(ts *testscript.TestScript, neg bool, args []string) {
	// Turn away a negation or a call without requests
	if neg || len(args) == 0 {
		ts.Fatalf("usage: approvals window|signing|job...")
	}
	work := ts.Getenv("WORK")
	state := homeState(work, homes.Default)
	ts.Check(os.MkdirAll(state, 0o700))
	logFile, err := os.OpenFile(filepath.Join(state, "host.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	ts.Check(err)
	answers, err := os.Create(filepath.Join(work, "answers.log"))
	ts.Check(err)
	rec := audit.New(audit.Options{Log: slog.New(slog.NewJSONHandler(logFile, nil)), Version: fixture.Version})
	q := approval.New(approval.Options{Answered: rec.Approval})
	l, err := relay.Listen(filepath.Join(state, "control.sock"))
	ts.Check(err)
	ctx, stop := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	var mu sync.Mutex
	wg.Go(func() {
		_ = hostd.ServeControl(ctx, l, hostd.Info{Version: fixture.Version, PID: os.Getpid(), Home: work}, hostd.Controls{Stop: stop, Approvals: q}, slog.New(slog.DiscardHandler))
	})
	// File each request in turn, so the IDs follow the order the words name them in
	for i, word := range args {
		r, ok := requests[word]
		// Turn away a word that names no request
		if !ok {
			ts.Fatalf("approvals: unknown request %q", word)
		}
		wg.Go(func() {
			e, err := q.Ask(ctx, r, answerTime)
			// Note the answer the producer heard, once the script answered it
			if err == nil {
				mu.Lock()
				defer mu.Unlock()
				_, _ = fmt.Fprintf(answers, "%s %s %s\n", e.ID, e.State, e.For)
			}
		})
		deadline := time.Now().Add(answerTime)
		// Wait until the request shows in the queue
		for len(q.List()) <= i {
			// Stop once the producer has had time enough to file it
			if time.Now().After(deadline) {
				ts.Fatalf("approvals: %s never showed in the queue", word)
			}
			time.Sleep(time.Millisecond)
		}
	}
	ts.Defer(func() {
		stop()
		wg.Wait()
		_ = answers.Close()
		_ = logFile.Close()
	})
}

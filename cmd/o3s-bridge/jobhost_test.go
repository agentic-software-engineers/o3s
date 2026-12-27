//go:build unix

package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/rogpeppe/go-internal/testscript"

	"github.com/agentic-software-engineers/o3s/internal/approval"
	"github.com/agentic-software-engineers/o3s/internal/audit"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/job"
	"github.com/agentic-software-engineers/o3s/internal/jobhost"
	"github.com/agentic-software-engineers/o3s/internal/project"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/status"
	"github.com/agentic-software-engineers/o3s/internal/workspace"
)

// scriptJob is the job the scripts run: it plans and applies from main and hands back its state and its log.
func scriptJob(name string) config.Job {
	return config.Job{
		Name:     name,
		Project:  fixture.GitHost + "/" + fixture.Repo,
		From:     config.FromMain,
		Approve:  []string{config.ApprovePolicy, config.ApprovePlan},
		Plan:     []string{fixture.PlanStep},
		PlanFile: fixture.PlanFile,
		Apply:    []string{fixture.ApplyStep},
		Limits:   config.JobLimits{Time: fixture.JobTime, CPUs: fixture.JobCPUs, Memory: fixture.JobMemory, PIDs: fixture.JobPIDs},
		Returns:  []string{fixture.EncryptedState, config.ReturnLog},
	}
}

// origin stands in for the project's origin on top of the host's copies: it serves on main the commit the last bundle
// brought.
type origin struct {
	job.Git
	mu   sync.Mutex
	head string
}

// Unbundle stores the bundle in the copy and notes the commit its HEAD names.
func (o *origin) Unbundle(ctx context.Context, repo string, bundle io.Reader, bound int64) (map[string]string, error) {
	refs, err := o.Git.Unbundle(ctx, repo, bundle, bound)
	o.mu.Lock()
	defer o.mu.Unlock()
	o.head = refs["HEAD"]
	return refs, err
}

// RemoteRefs serves the last bundle's commit on main.
func (o *origin) RemoteRefs(context.Context, string, *job.Credential) (map[string]string, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return map[string]string{fixture.MainRef: o.head}, nil
}

// scriptRunner writes each phase's line, keeps a plan file, and hands back the state from the apply, which fails with
// exit code 3 for the fixture's other job.
type scriptRunner struct {
	dir string
}

// Plan writes the plan's line and keeps a plan file.
func (r scriptRunner) Plan(_ context.Context, _ config.Job, src job.Source, log io.Writer) (job.Plan, error) {
	_, _ = io.WriteString(log, "planned\n")
	path := filepath.Join(r.dir, "example.plan")
	err := os.WriteFile(path, []byte(fixture.PlanHash), 0o600)
	return job.Plan{Path: path, Hash: fixture.PlanHash, Source: src}, err
}

// Apply writes the apply's line and hands back the state, failing for the other job.
func (r scriptRunner) Apply(_ context.Context, j config.Job, _ job.Plan, log io.Writer) ([]job.Return, error) {
	_, _ = io.WriteString(log, "applied\n")
	// Fail the other job's apply with its own code
	if j.Name == fixture.OtherJob {
		return nil, &job.StepError{Phase: config.ApplyPhase, Code: 3}
	}
	return []job.Return{{Path: fixture.EncryptedState, Data: []byte(fixture.SecretValue + "\n")}}, nil
}

// allowing allows every step it is asked.
type allowing struct{}

// Ask allows the request.
func (allowing) Ask(_ context.Context, r approval.Request, _ time.Duration) (approval.Entry, error) {
	return approval.Entry{Request: r, ID: fixture.ApprovalID, State: status.Allowed, By: approval.ByUser}, nil
}

// hostJobs serves a home's jobs on the job socket in the script's run folder until the script ends: a home that holds
// the fixture's job and its other job and lists the project the scripts check out.
func hostJobs(env *testscript.Env) error {
	dir := filepath.Join(env.WorkDir, "home")
	// Hand back a home that stays unmade
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	c := config.New()
	c.Jobs = []config.Job{scriptJob(fixture.Job), scriptJob(fixture.OtherJob)}
	// Hand back settings that fail to write
	if err := c.Save(dir); err != nil {
		return err
	}
	repo, err := project.Parse(fixture.GitHost + "/" + fixture.Repo)
	// Hand back a project that fails to read
	if err != nil {
		return err
	}
	// Hand back a workspace that fails to start
	if err := os.WriteFile(home.Workspace(dir), []byte(`{"folders": []}`), 0o600); err != nil {
		return err
	}
	ws, err := workspace.Load(home.Workspace(dir))
	// Hand back a workspace that fails to read
	if err != nil {
		return err
	}
	// Hand back a project the workspace turns away
	if err := ws.Add(workspace.Folder{Path: repo.Path()}); err != nil {
		return err
	}
	// Hand back a workspace that fails to write
	if err := ws.Save(home.Workspace(dir)); err != nil {
		return err
	}
	s := jobhost.New(jobhost.Options{
		Home:   dir,
		Copies: filepath.Join(env.WorkDir, "copies"),
		Repos:  &origin{},
		Runner: func(audit.Trail) jobhost.Runner { return scriptRunner{dir: env.WorkDir} },
		Asker:  allowing{},
		Answer: time.Minute,
		Log:    slog.New(slog.DiscardHandler),
	})
	r := relay.New(relay.Unix{Dir: filepath.Join(env.WorkDir, "run")})
	_ = r.Handle(relay.Job, s.Handle)
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- r.Serve(ctx) }()
	env.Defer(func() {
		cancel()
		// Note a host that fails to stop cleanly
		if err := <-served; err != nil {
			env.T().Log("the job socket stopped with", err)
		}
	})
	// Go on once the socket listens, or hand back a socket that fails to
	select {
	case <-r.Listening():
		return nil
	case err := <-served:
		return err
	}
}

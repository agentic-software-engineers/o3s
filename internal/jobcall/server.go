package jobcall

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/approval"
	"github.com/agentic-software-engineers/o3s/internal/audit"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/job"
	"github.com/agentic-software-engineers/o3s/internal/project"
	"github.com/agentic-software-engineers/o3s/internal/status"
	"github.com/agentic-software-engineers/o3s/internal/workspace"
)

// Runner runs a job's phases: the plan in a fresh container on the source, then the apply of exactly that plan, on the
// plan's source, in a second one.
type Runner interface {
	Plan(ctx context.Context, j config.Job, src job.Source, log io.Writer) (job.Plan, error)
	Apply(ctx context.Context, j config.Job, plan job.Plan, log io.Writer) ([]job.Return, error)
}

// Options are what the host answers the cage's job calls with.
type Options struct {
	// Home is the home's folder on the host, which holds its settings and its workspace.
	Home string
	// Copies is the folder the read-only copies of the projects lie in, each below its host, owner and name.
	Copies string
	// Repos keeps the copies and lists the refs of a project's origin.
	Repos job.Repos
	// Credential is what the host presents to a project's origin, the home's marker the proxy swaps for the secret it
	// binds to the origin's host, and nothing where it is empty.
	Credential *job.Credential
	// Runner makes the runner of one phase, whose proxy and DNS record their decisions on the trail, and the home runs
	// no host jobs while it is empty.
	Runner func(trail audit.Trail) Runner
	// Asker asks the user for each step of a job.
	Asker approval.Asker
	// Audit records each phase of a run, and records nothing while it is empty.
	Audit *audit.Recorder
	// Answer is how long the user has to answer each step, and a quarter of an hour where it is zero.
	Answer time.Duration
	// RunID names each run, and a random ID does where it is empty.
	RunID func() string
	// Bounds are the bounds of each call's streams.
	Bounds Bounds
	// Stall is how long the cage has to take each frame of the answer, and half a minute where it is zero.
	Stall time.Duration
	// Log takes the host's notes on each call.
	Log *slog.Logger
}

// maxAsk is the longest ask the host reads.
const maxAsk = 4096

// defaultAnswer is how long the user has to answer each step where the options leave it open.
const defaultAnswer = 15 * time.Minute

// defaultStall is how long the cage has to take each frame where the options leave it open.
const defaultStall = 30 * time.Second

// queued is how many frames wait for the cage before the log's frames give way.
const queued = 64

// Server answers the cage's job calls.
type Server struct {
	o Options
	// mu guards running.
	mu sync.Mutex
	// running holds each job that runs now, so that each job's state serves one run at a time.
	running map[string]bool
}

// New makes a server with the options, filling the ones left empty.
func New(o Options) *Server {
	// Give the user a quarter of an hour where the options leave the time open
	if o.Answer <= 0 {
		o.Answer = defaultAnswer
	}
	// Name each run at random where the options name no way
	if o.RunID == nil {
		o.RunID = randomID
	}
	// Discard the notes while the options leave the log empty
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	// Give the cage half a minute per frame where the options leave the time open
	if o.Stall <= 0 {
		o.Stall = defaultStall
	}
	o.Bounds = o.Bounds.orDefaults()
	return &Server{o: o, running: map[string]bool{}}
}

// randomID is a random ID of sixteen hex digits.
func randomID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Handle answers one call on the connection, and closes it at the call's end. The call ends with the cage: a cage that
// hangs up or stops reading cancels the job's steps.
func (s *Server) Handle(ctx context.Context, c net.Conn) {
	defer c.Close()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	out := sending(c, s.o.Stall, cancel)
	code, err := s.serve(ctx, bufio.NewReaderSize(c, maxAsk), out, cancel)
	// Note a call that ended in a failure
	if err != nil {
		s.o.Log.Info("job call ended", "err", err, "code", code)
	}
	out.end(code, err)
}

// serve reads the ask and the bundle, proves the commit, asks for each step, runs the job, and hands back the job's
// exit code with the failure that ended it.
func (s *Server) serve(ctx context.Context, r *bufio.Reader, out *frames, cancel context.CancelCauseFunc) (int, error) {
	a, err := readAsk(r)
	// Hand back an ask that fails to read
	if err != nil {
		return 1, err
	}
	j, err := s.job(a.Job)
	// Hand back a job the home lacks
	if err != nil {
		return 1, err
	}
	release, err := s.hold(j.Name)
	// Turn away a job that runs already
	if err != nil {
		return 1, err
	}
	defer release()
	repo, err := s.project(a.Project)
	// Hand back a project the workspace lacks
	if err != nil {
		return 1, err
	}
	// Turn away a bundle past its bound before reading it
	if a.Size > s.o.Bounds.Bundle {
		return 1, bounded(ErrBundleTooLarge, s.o.Bounds.Bundle)
	}
	src, err := s.source(ctx, repo, j, a, io.LimitReader(r, a.Size))
	// Hand back a commit the bundle or the origin fails to prove
	if err != nil {
		return 1, err
	}
	// Turn away a home that runs no host jobs
	if s.o.Runner == nil {
		return 1, ErrNoRunner
	}
	go watch(r, cancel)
	log := out.logFor(j, s.o.Bounds.Log)
	code, err := s.run(ctx, j, repo, src, log, out)
	return code, errors.Join(err, context.Cause(ctx), log.overflow())
}

// hold marks the job as running until the release it hands back, and turns away a job that runs already.
func (s *Server) hold(name string) (func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Turn away a second run of the job
	if s.running[name] {
		return nil, fmt.Errorf("%w: %s", ErrRunning, name)
	}
	s.running[name] = true
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.running, name)
	}, nil
}

// watch reads the connection past the bundle, where the cage sends nothing more, and ends the call once the cage
// hangs up.
func watch(r io.Reader, cancel context.CancelCauseFunc) {
	_, _ = io.Copy(io.Discard, r)
	cancel(ErrHungUp)
}

// readAsk reads the ask, a line of JSON.
func readAsk(r *bufio.Reader) (Ask, error) {
	line, err := r.ReadSlice('\n')
	// Hand back an ask that ends early or runs past its bound
	if err != nil {
		return Ask{}, fmt.Errorf("read the ask: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.DisallowUnknownFields()
	var a Ask
	// Hand back an ask in another shape, or with a field outside the ask's own
	if err := dec.Decode(&a); err != nil {
		return Ask{}, fmt.Errorf("read the ask: %w", err)
	}
	return a, nil
}

// job finds the job in the home's settings as they stand.
func (s *Server) job(name string) (config.Job, error) {
	c, err := config.Load(s.o.Home)
	// Hand back settings that fail to read
	if err != nil {
		return config.Job{}, err
	}
	j, ok := c.FindJob(name)
	// Name a job the settings lack
	if !ok {
		return config.Job{}, fmt.Errorf("%w %s", config.ErrUnknownJob, name)
	}
	return j, nil
}

// project finds the project in the home's workspace by its host, owner and name.
func (s *Server) project(name string) (project.Repository, error) {
	repo, err := project.Parse(name)
	// Hand back a project in another shape
	if err != nil {
		return project.Repository{}, fmt.Errorf("%w: %w", ErrUnknownProject, err)
	}
	ws, err := workspace.Load(home.Workspace(s.o.Home))
	// Hand back a workspace that fails to read
	if err != nil {
		return project.Repository{}, fmt.Errorf("%w: %w", ErrUnknownProject, err)
	}
	// Turn away a project the workspace lists nowhere
	if !slices.ContainsFunc(ws.Folders(), func(f workspace.Folder) bool { return f.Path == repo.Path() }) {
		return project.Repository{}, fmt.Errorf("%w: %s", ErrUnknownProject, repo.Short())
	}
	return repo, nil
}

// source stores the bundle in the project's copy and hands back the job's source once the bundle holds the commit and
// origin serves it under the ref the job runs from: the head of main for a job from main, and the head of a pull
// request for a job on one.
func (s *Server) source(ctx context.Context, repo project.Repository, j config.Job, a Ask, bundle io.Reader) (job.Source, error) {
	dir := filepath.Join(s.o.Copies, filepath.FromSlash(repo.Short()))
	refs, err := s.o.Repos.Unbundle(ctx, dir, bundle)
	// Hand back a bundle that fails to store
	if err != nil {
		return job.Source{}, fmt.Errorf("store the bundle: %w", err)
	}
	// Turn away a commit the bundle holds under none of its refs
	if !slices.Contains(slices.Collect(maps.Values(refs)), a.Commit) {
		return job.Source{}, fmt.Errorf("%w: %s", ErrUnbundled, a.Commit)
	}
	origin := job.Origin{URL: "https://" + repo.Short(), Credential: s.o.Credential}
	src, err := job.NewSource(ctx, s.o.Repos, j, dir, origin, a.Commit)
	// Hand back a commit origin leaves unserved
	if err != nil {
		return job.Source{}, err
	}
	// Turn away a checkout at another commit than the head of origin's main
	if src.Commit() != a.Commit {
		return job.Source{}, fmt.Errorf("%w: origin's main is at %s, the checkout at %s", ErrNotMain, src.Commit(), a.Commit)
	}
	return src, nil
}

// run asks for the policy, plans, asks for the plan, and applies, each where the job's policy names it, and hands back
// the job's exit code with the failure that ended it.
func (s *Server) run(ctx context.Context, j config.Job, repo project.Repository, src job.Source, log io.Writer, out *frames) (int, error) {
	policy, err := json.Marshal(j)
	// Hand back a policy that fails to render
	if err != nil {
		return 1, err
	}
	span, err := time.ParseDuration(j.Limits.Time)
	// Hand back a time limit in another shape
	if err != nil {
		return 1, err
	}
	ask := approval.Job{Name: j.Name, Project: repo.Short(), Policy: policy, Commit: src.Commit()}
	// Ask for the policy before the plan runs, where the policy names it
	if slices.Contains(j.Approve, config.ApprovePolicy) {
		ask.Step = approval.StepPolicy
		// Hand back a policy the user leaves unapproved
		if err := s.approve(ctx, ask, span); err != nil {
			return 1, err
		}
	}
	run := audit.JobRun{ID: s.o.RunID(), Job: j.Name, Phase: config.PlanPhase, Project: repo.Short(), Commit: src.Commit()}
	s.o.Audit.Started(run)
	plan, err := s.o.Runner(s.o.Audit.Job(run)).Plan(ctx, j, src, log)
	run.PlanHash = plan.Hash
	s.o.Audit.Ended(run, codeOf(err))
	// Hand back a plan that failed
	if err != nil {
		return codeOf(err), err
	}
	// End a job that plans alone, its plan gone with nothing to apply it
	if j.From != config.FromMain || len(j.Apply) == 0 {
		return 0, os.Remove(plan.Path)
	}
	// Ask for the plan before the apply runs, where the policy names it
	if slices.Contains(j.Approve, config.ApprovePlan) {
		ask.Step, ask.PlanHash = approval.StepPlan, plan.Hash
		// Hand back a plan the user leaves unapproved, its file gone
		if err := s.approve(ctx, ask, span); err != nil {
			return 1, errors.Join(err, os.Remove(plan.Path))
		}
	}
	run.Phase = config.ApplyPhase
	s.o.Audit.Started(run)
	returns, err := s.o.Runner(s.o.Audit.Job(run)).Apply(ctx, j, plan, log)
	s.o.Audit.Ended(run, codeOf(err))
	return codeOf(err), errors.Join(err, out.returns(returns, s.o.Bounds.Returns))
}

// approve asks the user for a step of the job and hands back its denial.
func (s *Server) approve(ctx context.Context, ask approval.Job, span time.Duration) error {
	e, err := s.o.Asker.Ask(ctx, approval.Request{Job: &ask, For: span}, s.o.Answer)
	// Hand back an ask that failed
	if err != nil {
		return err
	}
	// Name a step the user or the timeout denied
	if e.State != status.Allowed {
		return fmt.Errorf("%w: %s by %s", ErrDenied, ask.Step, e.By)
	}
	return nil
}

// codeOf is the exit code a phase ended with: zero where it ended well, a step's own where a step failed, and one where
// the phase failed otherwise.
func codeOf(err error) int {
	var step *job.StepError
	// Read each failure in its own way
	switch {
	case err == nil:
		return 0
	case errors.As(err, &step):
		return step.Code
	}
	return 1
}

// frames writes the host's answer to the cage, one frame at a time and each within the stall, so that a cage which
// stops reading ends the call instead of holding the job.
type frames struct {
	queue chan frame
	done  chan struct{}
}

// sending starts writing frames to the connection, and ends the call with ErrStalled once the cage takes a frame
// past the stall.
func sending(c net.Conn, stall time.Duration, cancel context.CancelCauseFunc) *frames {
	f := &frames{queue: make(chan frame, queued), done: make(chan struct{})}
	go func() {
		defer close(f.done)
		enc := json.NewEncoder(c)
		var failed error
		// Write each frame within the stall, and let the rest go once one fails
		for fr := range f.queue {
			// Let the frame go once the cage fails to take one
			if failed != nil {
				continue
			}
			_ = c.SetWriteDeadline(time.Now().Add(stall))
			// End the call with the cage that failed to take the frame
			if failed = enc.Encode(fr); failed != nil {
				cancel(fmt.Errorf("%w: %w", ErrStalled, failed))
			}
		}
	}()
	return f
}

// send queues one frame, waiting for room in the queue, which the writer frees within the stall per frame.
func (f *frames) send(fr frame) {
	f.queue <- fr
}

// offer queues one frame where the queue has room, and reports whether it did.
func (f *frames) offer(fr frame) bool {
	// Queue the frame where the queue has room
	select {
	case f.queue <- fr:
		return true
	default:
		return false
	}
}

// end writes the call's end with the exit code and the failure that ended it, and waits until the writer is done.
func (f *frames) end(code int, err error) {
	fr := frame{Exit: &code}
	// Name the failure that ended the call
	if err != nil {
		fr.Error = err.Error()
	}
	f.send(fr)
	close(f.queue)
	<-f.done
}

// returns writes each file the job hands back, once all of them together keep to the bound.
func (f *frames) returns(files []job.Return, bound int64) error {
	var size int64
	// Add up every file's size
	for _, r := range files {
		size += int64(len(r.Data))
	}
	// Turn away returns past their bound
	if size > bound {
		return bounded(ErrReturnsTooLarge, bound)
	}
	// Write each file
	for _, r := range files {
		f.send(frame{Return: &file{Path: r.Path, Data: r.Data}})
	}
	return nil
}

// logFor is the writer the job's log goes to: frames to the cage up to the bound, where the job hands back its log,
// and nowhere otherwise.
func (f *frames) logFor(j config.Job, bound int64) *logWriter {
	return &logWriter{f: f, left: bound, bound: bound, kept: slices.Contains(j.Returns, config.ReturnLog)}
}

// logWriter carries the job's log to the cage up to its bound, and keeps the rest on the host once the cage falls
// behind, so that the job never waits for the cage.
type logWriter struct {
	f      *frames
	mu     sync.Mutex
	kept   bool
	left   int64
	bound  int64
	over   bool
	behind bool
}

// Write sends the part of the log within the bound, and notes a log that runs past it or a cage that falls behind.
func (w *logWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	// Leave the log on the host where the job keeps it there, past its bound, or past a cage that fell behind
	if !w.kept || w.over || w.behind {
		return len(p), nil
	}
	part := p[:min(int64(len(p)), w.left)]
	w.left -= int64(len(part))
	w.over = len(part) < len(p)
	// Send the part within the bound, while the cage keeps up
	if len(part) > 0 {
		w.behind = !w.f.offer(frame{Log: string(part)})
	}
	return len(p), nil
}

// overflow names a log that ran past its bound or that the cage fell behind on.
func (w *logWriter) overflow() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	// Name the way the log stopped
	switch {
	case w.over:
		return bounded(ErrLogTooLarge, w.bound)
	case w.behind:
		return fmt.Errorf("%w: the rest of the log stays on the host", ErrStalled)
	}
	return nil
}

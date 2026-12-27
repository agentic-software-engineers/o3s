package jobhost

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
	"github.com/agentic-software-engineers/o3s/internal/jobcall"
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
	// Credential names what the host presents to the origin on a host: the marker of the secret the home binds to the
	// host, which the proxy swaps for the secret. The host presents nothing where it or its answer is empty.
	Credential func(host string) *job.Credential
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
	err = errors.Join(err, out.end(code, err))
	// Note a call that ended in a failure
	if err != nil {
		s.o.Log.Info("job call ended", "err", err, "code", code)
	}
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
	// Turn away a call for the job in another project than its policy names
	if a.Project != j.Project {
		return 1, fmt.Errorf("%w: %s runs in %s", ErrOtherProject, j.Name, j.Project)
	}
	// Hand back a project the workspace lacks
	if err := s.listed(j.Project); err != nil {
		return 1, err
	}
	// Turn away a bundle past its bound before reading it
	if a.Size > s.o.Bounds.Bundle {
		return 1, job.BundleTooLarge(s.o.Bounds.Bundle)
	}
	src, err := s.source(ctx, j, a, io.LimitReader(r, a.Size))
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
	code, err := s.run(ctx, j, src, log, out)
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
func readAsk(r *bufio.Reader) (jobcall.Ask, error) {
	line, err := r.ReadSlice('\n')
	// Hand back an ask that ends early or runs past its bound
	if err != nil {
		return jobcall.Ask{}, fmt.Errorf("%w: %w", ErrMalformedAsk, err)
	}
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.DisallowUnknownFields()
	var a jobcall.Ask
	// Hand back an ask in another shape, or with a field outside the ask's own
	if err := dec.Decode(&a); err != nil {
		return jobcall.Ask{}, fmt.Errorf("%w: %w", ErrMalformedAsk, err)
	}
	// Turn away a bundle of fewer than no bytes
	if a.Size < 0 {
		return jobcall.Ask{}, fmt.Errorf("%w: a bundle of %d bytes", ErrMalformedAsk, a.Size)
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

// listed checks that the home's workspace lists the project, by its host, owner and name.
func (s *Server) listed(name string) error {
	repo, err := project.Parse(name)
	// Hand back a project in another shape
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnknownProject, err)
	}
	ws, err := workspace.Load(home.Workspace(s.o.Home))
	// Hand back a workspace that fails to read
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnknownProject, err)
	}
	// Turn away a project the workspace lists nowhere
	if !slices.ContainsFunc(ws.Folders(), func(f workspace.Folder) bool { return f.Path == repo.Path() }) {
		return fmt.Errorf("%w: %s", ErrUnknownProject, repo.Short())
	}
	return nil
}

// source stores the bundle in the copy of the project the job's policy names, and hands back the job's source once the
// bundle holds the commit and the source proves it against origin.
func (s *Server) source(ctx context.Context, j config.Job, a jobcall.Ask, bundle io.Reader) (job.Source, error) {
	dir := filepath.Join(s.o.Copies, filepath.FromSlash(j.Project))
	refs, err := s.o.Repos.Unbundle(ctx, dir, bundle, s.o.Bounds.Bundle)
	// Hand back a bundle that fails to store
	if err != nil {
		return job.Source{}, fmt.Errorf("store the bundle: %w", err)
	}
	// Turn away a commit the bundle holds under none of its refs
	if !slices.Contains(slices.Collect(maps.Values(refs)), a.Commit) {
		return job.Source{}, fmt.Errorf("%w: %s", ErrUnbundled, a.Commit)
	}
	return job.NewSource(ctx, s.o.Repos, j, s.o.Copies, s.credential(j.Project), a.Commit)
}

// credential is what the host presents to the origin of the project, by the project's host.
func (s *Server) credential(name string) *job.Credential {
	repo, err := project.Parse(name)
	// Present nothing where the options name no credential, or for a project in another shape
	if s.o.Credential == nil || err != nil {
		return nil
	}
	return s.o.Credential(repo.Host)
}

// run asks for the policy, plans, asks for the plan, and applies, each where the job's policy names it, and hands back
// the job's exit code with the failure that ended it.
func (s *Server) run(ctx context.Context, j config.Job, src job.Source, log io.Writer, out *frames) (int, error) {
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
	ask := approval.Job{Name: j.Name, Project: j.Project, Policy: policy, Commit: src.Commit()}
	// Ask for the policy before the plan runs, where the policy names it
	if slices.Contains(j.Approve, config.ApprovePolicy) {
		ask.Step = approval.StepPolicy
		// Hand back a policy the user leaves unapproved
		if err := s.approve(ctx, ask, span); err != nil {
			return 1, err
		}
	}
	run := audit.JobRun{ID: s.o.RunID(), Job: j.Name, Phase: config.PlanPhase, Project: j.Project, Commit: src.Commit()}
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

// frames writes the host's answer to the cage, each frame within the stall, so that a cage which stops reading ends
// the call instead of holding the job. The log waits on the host, within its bound, and goes out in frames as large as
// it has grown, ahead of every other frame.
type frames struct {
	mu     sync.Mutex
	log    []byte
	queue  []jobcall.Frame
	closed bool
	failed error
	wake   chan struct{}
	done   chan struct{}
}

// sending starts writing frames to the connection, and ends the call with ErrStalled once the cage takes a frame
// past the stall.
func sending(c net.Conn, stall time.Duration, cancel context.CancelCauseFunc) *frames {
	f := &frames{wake: make(chan struct{}, 1), done: make(chan struct{})}
	go func() {
		defer close(f.done)
		enc := json.NewEncoder(c)
		// Write each frame as it comes, until the answer ends
		for {
			fr, ok, closed := f.next()
			// Wait for the next frame, or end with the answer
			if !ok {
				// End the writer once the answer is complete
				if closed {
					return
				}
				<-f.wake
				continue
			}
			_ = c.SetWriteDeadline(time.Now().Add(stall))
			// End the call with the cage that failed to take the frame
			if err := enc.Encode(fr); err != nil {
				err = fmt.Errorf("%w: %w", ErrStalled, err)
				f.fail(err)
				cancel(err)
			}
		}
	}()
	return f
}

// next takes the next frame to write: the log that waits, in one frame, and then the next of the others.
func (f *frames) next() (jobcall.Frame, bool, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	// Take the frame that comes first
	switch {
	case len(f.log) > 0:
		fr := jobcall.Frame{Log: string(f.log)}
		f.log = nil
		return fr, true, false
	case len(f.queue) > 0:
		fr := f.queue[0]
		f.queue = f.queue[1:]
		return fr, true, false
	}
	return jobcall.Frame{}, false, f.closed
}

// fail keeps the failure, lets every frame still to write go, and keeps every later one from waiting.
func (f *frames) fail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failed, f.log, f.queue = err, nil, nil
}

// poke wakes the writer.
func (f *frames) poke() {
	// Wake the writer where nothing woke it yet
	select {
	case f.wake <- struct{}{}:
	default:
	}
}

// send queues one frame behind the log that waits.
func (f *frames) send(fr jobcall.Frame) {
	f.mu.Lock()
	// Queue the frame while the cage takes frames
	if f.failed == nil {
		f.queue = append(f.queue, fr)
	}
	f.mu.Unlock()
	f.poke()
}

// logs adds a piece of the log to the log that waits, and reports whether the cage still takes frames.
func (f *frames) logs(p []byte) bool {
	f.mu.Lock()
	ok := f.failed == nil
	// Keep the piece while the cage takes frames
	if ok {
		f.log = append(f.log, p...)
	}
	f.mu.Unlock()
	f.poke()
	return ok
}

// end writes the call's end with the exit code and the failure that ended it, waits until the writer is done, and
// hands back the failure that kept the cage from taking a frame.
func (f *frames) end(code int, err error) error {
	fr := jobcall.Frame{Exit: &code}
	// Name the failure that ended the call
	if err != nil {
		fr.Error = err.Error()
	}
	f.send(fr)
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
	f.poke()
	<-f.done
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.failed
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
		f.send(jobcall.Frame{Return: &jobcall.File{Path: r.Path, Data: r.Data}})
	}
	return nil
}

// logFor is the writer the job's log goes to: frames to the cage up to the bound, where the job hands back its log,
// and nowhere otherwise.
func (f *frames) logFor(j config.Job, bound int64) *logWriter {
	return &logWriter{f: f, left: bound, bound: bound, kept: slices.Contains(j.Returns, config.ReturnLog)}
}

// logWriter carries the job's log to the cage up to its bound, and keeps the rest on the host once the cage stalls,
// so that the job runs at its own pace.
type logWriter struct {
	f      *frames
	mu     sync.Mutex
	kept   bool
	left   int64
	bound  int64
	over   bool
	behind bool
}

// Write sends the part of the log within the bound, and notes a log that runs past it or a cage that stalled.
func (w *logWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	// Leave the log on the host where the job keeps it there, past its bound, or past a cage that stalled
	if !w.kept || w.over || w.behind {
		return len(p), nil
	}
	part := p[:min(int64(len(p)), w.left)]
	w.left -= int64(len(part))
	w.over = len(part) < len(p)
	// Send the part within the bound, while the cage takes frames
	if len(part) > 0 {
		w.behind = !w.f.logs(part)
	}
	return len(p), nil
}

// overflow names a log that ran past its bound or that a stalled cage left on the host.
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

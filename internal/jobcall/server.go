package jobcall

import (
	"bufio"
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
	"strings"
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

// Runner runs a job's phases: the plan in a fresh container, then the apply of exactly that plan in a second one.
type Runner interface {
	Plan(ctx context.Context, j config.Job, src job.Source, log io.Writer) (job.Plan, error)
	Apply(ctx context.Context, j config.Job, src job.Source, plan job.Plan, log io.Writer) ([]job.Return, error)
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
	// Log takes the host's notes on each call.
	Log *slog.Logger
}

// The refs a job runs from on its project's origin, by the ref the policy names.
const (
	mainRef    = "refs/heads/main"
	pullPrefix = "refs/pull/"
	pullSuffix = "/head"
)

// maxAsk is the longest ask the host reads.
const maxAsk = 4096

// defaultAnswer is how long the user has to answer each step where the options leave it open.
const defaultAnswer = 15 * time.Minute

// Server answers the cage's job calls.
type Server struct {
	o Options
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
	o.Bounds = o.Bounds.orDefaults()
	return &Server{o: o}
}

// randomID is a random ID of sixteen hex digits.
func randomID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Handle answers one call on the connection, and closes it at the call's end.
func (s *Server) Handle(ctx context.Context, c net.Conn) {
	defer c.Close()
	out := &frames{enc: json.NewEncoder(c)}
	code, err := s.serve(ctx, bufio.NewReaderSize(c, maxAsk), out)
	// Note a call that ended in a failure
	if err != nil {
		s.o.Log.Info("job call ended", "err", err, "code", code)
	}
	out.end(code, err)
}

// serve reads the ask and the bundle, proves the commit, asks for each step, runs the job, and hands back the job's
// exit code with the failure that ended it.
func (s *Server) serve(ctx context.Context, r *bufio.Reader, out *frames) (int, error) {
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
	repo, err := s.project(a.Project)
	// Hand back a project the workspace lacks
	if err != nil {
		return 1, err
	}
	// Turn away a bundle past its bound before reading it
	if a.Size > s.o.Bounds.Bundle {
		return 1, bounded(ErrBundleTooLarge, s.o.Bounds.Bundle)
	}
	src, err := s.source(ctx, repo, a, io.LimitReader(r, a.Size))
	// Hand back a commit the bundle or the origin fails to prove
	if err != nil {
		return 1, err
	}
	// Prove the commit against the ref the job runs from
	if err := s.onOrigin(ctx, repo, j, a.Commit); err != nil {
		return 1, err
	}
	// Turn away a home that runs no host jobs
	if s.o.Runner == nil {
		return 1, ErrNoRunner
	}
	log := out.logFor(j, s.o.Bounds.Log)
	code, err := s.run(ctx, j, src, log, out)
	return code, errors.Join(err, log.overflow())
}

// readAsk reads the ask, a line of JSON.
func readAsk(r *bufio.Reader) (Ask, error) {
	line, err := r.ReadSlice('\n')
	// Hand back an ask that ends early or runs past its bound
	if err != nil {
		return Ask{}, fmt.Errorf("read the ask: %w", err)
	}
	var a Ask
	// Hand back an ask in another shape
	if err := json.Unmarshal(line, &a); err != nil {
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

// source stores the bundle in the project's copy and hands back the commit as the job's source, once the bundle holds
// it.
func (s *Server) source(ctx context.Context, repo project.Repository, a Ask, bundle io.Reader) (job.Source, error) {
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
	return job.Source{Repo: dir, Commit: a.Commit}, nil
}

// onOrigin proves the commit against the project's origin: the head of main for a job from main, and the head of a
// pull request for a job on one.
func (s *Server) onOrigin(ctx context.Context, repo project.Repository, j config.Job, commit string) error {
	refs, err := s.o.Repos.RemoteRefs(ctx, "https://"+repo.Short(), s.o.Credential)
	// Hand back an origin that fails to answer
	if err != nil {
		return err
	}
	// Take each ref the job runs from that names the commit
	for ref, at := range refs {
		// Name the ref the job runs from
		if at == commit && runsFrom(j.From, ref) {
			return nil
		}
	}
	return fmt.Errorf("%w %s: %s", ErrOffOrigin, j.From, commit)
}

// runsFrom reports whether a job from the ref its policy names runs from the origin's ref.
func runsFrom(from, ref string) bool {
	// Read each ref the policy names in its own way
	if from == config.FromPullRequest {
		number, ok := strings.CutPrefix(ref, pullPrefix)
		number, head := strings.CutSuffix(number, pullSuffix)
		return ok && head && number != "" && !strings.Contains(number, "/")
	}
	return ref == mainRef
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
	ask := approval.Job{Name: j.Name, Policy: policy, Commit: src.Commit}
	// Ask for the policy before the plan runs, where the policy names it
	if slices.Contains(j.Approve, config.ApprovePolicy) {
		ask.Step = approval.StepPolicy
		// Hand back a policy the user leaves unapproved
		if err := s.approve(ctx, ask, span); err != nil {
			return 1, err
		}
	}
	run := audit.JobRun{ID: s.o.RunID(), Job: j.Name, Phase: config.PlanPhase, Commit: src.Commit}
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
	returns, err := s.o.Runner(s.o.Audit.Job(run)).Apply(ctx, j, src, plan, log)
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

// frames writes the host's answer, one frame at a time.
type frames struct {
	mu  sync.Mutex
	enc *json.Encoder
}

// send writes one frame.
func (f *frames) send(fr frame) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_ = f.enc.Encode(fr)
}

// end writes the call's end with the exit code and the failure that ended it.
func (f *frames) end(code int, err error) {
	fr := frame{Exit: &code}
	// Name the failure that ended the call
	if err != nil {
		fr.Error = err.Error()
	}
	f.send(fr)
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

// logWriter carries the job's log to the cage up to its bound.
type logWriter struct {
	f     *frames
	mu    sync.Mutex
	kept  bool
	left  int64
	bound int64
	over  bool
}

// Write sends the part of the log within the bound, and notes a log that runs past it.
func (w *logWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	// Leave the log on the host where the job keeps it there, or past its bound
	if !w.kept || w.over {
		return len(p), nil
	}
	part := p[:min(int64(len(p)), w.left)]
	w.left -= int64(len(part))
	w.over = len(part) < len(p)
	// Send the part within the bound
	if len(part) > 0 {
		w.f.send(frame{Log: string(part)})
	}
	return len(p), nil
}

// overflow names a log that ran past its bound.
func (w *logWriter) overflow() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	// Name the bound the log passed
	if w.over {
		return bounded(ErrLogTooLarge, w.bound)
	}
	return nil
}

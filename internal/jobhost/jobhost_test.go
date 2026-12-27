package jobhost_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/approval"
	"github.com/agentic-software-engineers/o3s/internal/audit"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/job"
	"github.com/agentic-software-engineers/o3s/internal/jobcall"
	"github.com/agentic-software-engineers/o3s/internal/jobhost"
	"github.com/agentic-software-engineers/o3s/internal/project"
	"github.com/agentic-software-engineers/o3s/internal/status"
	"github.com/agentic-software-engineers/o3s/internal/workspace"
)

// aProject is the project the jobs run in, by host, owner and name.
const aProject = fixture.Project

// anotherProject is a second project of the home's workspace, which no job runs in.
var anotherProject = fixture.GitHost + "/" + fixture.Repo

// aJob is a job that plans and applies from main, its policy and its plan approved, handing back a file and its log.
func aJob() config.Job {
	return config.Job{
		Name:     fixture.Job,
		Project:  aProject,
		From:     config.FromMain,
		Approve:  []string{config.ApprovePolicy, config.ApprovePlan},
		Plan:     []string{fixture.InitStep, fixture.PlanStep},
		PlanFile: fixture.PlanFile,
		Apply:    []string{fixture.InitStep, fixture.ApplyStep},
		Limits:   config.JobLimits{Time: fixture.JobTime, CPUs: fixture.JobCPUs, Memory: fixture.JobMemory, PIDs: fixture.JobPIDs},
		Returns:  []string{fixture.EncryptedState, config.ReturnLog},
	}
}

// aPullRequestJob is a job that plans on the head of a pull request alone, its policy approved, handing back its log.
func aPullRequestJob() config.Job {
	j := aJob()
	j.Name, j.From, j.Apply, j.Approve, j.Returns = fixture.OtherJob, config.FromPullRequest, nil, []string{config.ApprovePolicy}, []string{config.ReturnLog}
	return j
}

// aHome writes a home whose settings hold the jobs and whose workspace lists the jobs' project and another one.
func aHome(t *testing.T, jobs ...config.Job) string {
	t.Helper()
	dir := t.TempDir()
	c := config.New()
	c.Jobs = jobs
	// Stop on settings that fail to write
	if err := c.Save(dir); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Stop on a workspace that fails to start
	if err := os.WriteFile(home.Workspace(dir), []byte(`{"folders": []}`), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	ws, err := workspace.Load(home.Workspace(dir))
	// Stop on a workspace that fails to read
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// List each project in the workspace
	for _, name := range []string{aProject, anotherProject} {
		repo, _ := project.Parse(name)
		// Stop on a project the workspace turns away
		if err := ws.Add(workspace.Folder{Path: repo.Path()}); err != nil {
			t.Fatalf("Setup: %v", err)
		}
	}
	// Stop on a workspace that fails to write
	if err := ws.Save(home.Workspace(dir)); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return dir
}

// repos stands in for the host's copies: a bundle holds the commit it is made for, and the origin serves the refs given.
type repos struct {
	job.Repos
	mu      sync.Mutex
	commit  string
	origin  map[string]string
	asked   []string
	creds   []*job.Credential
	bundled []byte
}

// Unbundle keeps the bundle and names the stand-in's commit under HEAD.
func (r *repos) Unbundle(_ context.Context, _ string, bundle io.Reader, _ int64) (map[string]string, error) {
	data, err := io.ReadAll(bundle)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.bundled = data
	return map[string]string{"HEAD": r.commit}, err
}

// Holds finds every commit in the copy.
func (r *repos) Holds(context.Context, string, string) error {
	return nil
}

// RemoteRefs notes the remote asked for and hands back the origin's refs.
func (r *repos) RemoteRefs(_ context.Context, url string, cred *job.Credential) (map[string]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asked = append(r.asked, url)
	r.creds = append(r.creds, cred)
	return r.origin, nil
}

// runner stands in for the job's runner: each phase writes a line to the log, the plan keeps a file, and the apply hands
// back the returns given.
type runner struct {
	mu       sync.Mutex
	phases   []string
	planErr  error
	applyErr error
	returns  []job.Return
	dir      string
	burst    []string
}

// Plan writes the plan's line and keeps a plan file under the fixture's hash.
func (r *runner) Plan(_ context.Context, _ config.Job, src job.Source, log io.Writer) (job.Plan, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.phases = append(r.phases, config.PlanPhase)
	_, _ = io.WriteString(log, "planned\n")
	// Write each line of the burst on its own, as a job that prints fast does
	for _, line := range r.burst {
		_, _ = io.WriteString(log, line)
	}
	path := filepath.Join(r.dir, "example.plan")
	_ = os.WriteFile(path, []byte(fixture.PlanHash), 0o600)
	return job.Plan{Path: path, Hash: fixture.PlanHash, Source: src}, r.planErr
}

// Apply writes the apply's line and hands back the returns.
func (r *runner) Apply(_ context.Context, _ config.Job, _ job.Plan, log io.Writer) ([]job.Return, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.phases = append(r.phases, config.ApplyPhase)
	_, _ = io.WriteString(log, "applied\n")
	return r.returns, r.applyErr
}

// asker answers each step of a job as the answers give, allowing every step they leave out, and keeps the requests.
type asker struct {
	mu       sync.Mutex
	answers  map[approval.Step]status.Word
	requests []approval.Request
}

// Ask keeps the request and answers it.
func (a *asker) Ask(_ context.Context, r approval.Request, _ time.Duration) (approval.Entry, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.requests = append(a.requests, r)
	state := status.Allowed
	// Take the answer the test gives the step
	if w, ok := a.answers[r.Job.Step]; ok {
		state = w
	}
	return approval.Entry{Request: r, ID: fixture.ApprovalID, State: state, By: approval.ByUser}, nil
}

// world is everything a call meets on the host, with what the cage got back.
type world struct {
	home   string
	repos  *repos
	runner *runner
	asker  *asker
	events bytes.Buffer
	bounds jobhost.Bounds
	notes  notes
	// credential is what the host presents to an origin's host, nothing where it is empty.
	credential func(host string) *job.Credential
}

// notes keeps the host's notes on its calls.
type notes struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

// Write keeps a note.
func (n *notes) Write(p []byte) (int, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.buf.Write(p)
}

// String is every note so far.
func (n *notes) String() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.buf.String()
}

// aBurst is a log of many more lines than the host's frames queue, each written on its own.
func aBurst() []string {
	lines := make([]string, 4096)
	// Name each line by its place
	for i := range lines {
		lines[i] = fmt.Sprintf("%s %d\n", fixture.PlanStep, i)
	}
	return lines
}

// aWorld makes a host whose home holds the jobs, whose origin serves the fixture's commit on main and on a pull request,
// and whose runner hands back the encrypted state.
func aWorld(t *testing.T, jobs ...config.Job) *world {
	t.Helper()
	return &world{
		home:   aHome(t, jobs...),
		repos:  &repos{commit: fixture.Commit, origin: map[string]string{fixture.MainRef: fixture.Commit, fixture.PullRef: fixture.Commit}},
		runner: &runner{dir: t.TempDir(), returns: []job.Return{{Path: fixture.EncryptedState, Data: []byte(fixture.SecretValue)}}},
		asker:  &asker{},
	}
}

// result is what the cage got back from a call.
type result struct {
	code  int
	err   error
	log   string
	files map[string]string
}

// call asks the host for the job from the cage at the commit, the bundle on its way, and hands back what came back.
func (w *world) call(t *testing.T, name, commit string, bundle []byte) result {
	t.Helper()
	rec := audit.New(audit.Options{File: &w.events, OCSF: func() bool { return true }, Now: func() time.Time { return fixture.Now }})
	s := jobhost.New(jobhost.Options{
		Home:       w.home,
		Copies:     t.TempDir(),
		Repos:      w.repos,
		Runner:     func(audit.Trail) jobhost.Runner { return w.runner },
		Asker:      w.asker,
		Audit:      rec,
		Answer:     time.Minute,
		RunID:      func() string { return fixture.JobRunID },
		Bounds:     w.bounds,
		Credential: w.credential,
		Log:        slog.New(slog.DiscardHandler),
	})
	host, cage := net.Pipe()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	served := make(chan struct{})
	go func() {
		s.Handle(ctx, host)
		close(served)
	}()
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	// Stop on a workspace that fails to open
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	defer root.Close()
	var log strings.Builder
	a := jobcall.Ask{Job: name, Project: aProject, Commit: commit, Size: int64(len(bundle))}
	code, err := jobcall.Call(ctx, cage, a, bytes.NewReader(bundle), &log, root)
	_ = cage.Close()
	<-served
	return result{code: code, err: err, log: log.String(), files: filesIn(t, dir)}
}

// filesIn reads every file below the folder by its slash-separated path.
func filesIn(t *testing.T, dir string) map[string]string {
	t.Helper()
	root, err := os.OpenRoot(dir)
	// Stop on a folder that fails to open
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	defer root.Close()
	out := map[string]string{}
	_ = fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		// Read each file the walk meets
		if err == nil && !d.IsDir() {
			data, _ := fs.ReadFile(root.FS(), path)
			out[path] = string(data)
		}
		return nil
	})
	return out
}

// steps lists the steps the asker was asked, with the plan hash each named.
func (w *world) steps() []string {
	var out []string
	// Name each request by its step and plan hash
	for _, r := range w.asker.requests {
		out = append(out, string(r.Job.Step)+" "+r.Job.PlanHash)
	}
	return out
}

// A job from main asks the user for its policy before the plan and for its plan before the apply, runs both, and hands
// the cage its log and its returns alone.
func TestAJobFromMainRunsBothPhasesOnceApproved(t *testing.T) {
	w := aWorld(t, aJob())

	got := w.call(t, fixture.Job, fixture.Commit, []byte(fixture.Commit))

	// Require a run that ended well
	if got.err != nil || got.code != 0 {
		t.Fatalf("Call() = %d, %v, want 0", got.code, got.err)
	}
	// Require the policy asked before the plan, and the plan asked under its hash
	if diff := cmp.Diff([]string{"policy ", "plan " + fixture.PlanHash}, w.steps()); diff != "" {
		t.Errorf("steps asked (-want +got):\n%s", diff)
	}
	// Require both phases in turn
	if diff := cmp.Diff([]string{config.PlanPhase, config.ApplyPhase}, w.runner.phases); diff != "" {
		t.Errorf("phases run (-want +got):\n%s", diff)
	}
	// Require the log and the returned file
	if got.log != "planned\napplied\n" || !cmp.Equal(map[string]string{fixture.EncryptedState: fixture.SecretValue}, got.files) {
		t.Errorf("log %q, files %v, want both phases' lines and the encrypted state", got.log, got.files)
	}
	// Require the origin asked for its refs where the project lives
	if !slices.Equal(w.repos.asked, []string{"https://" + aProject}) {
		t.Errorf("remotes asked = %v, want the project's origin", w.repos.asked)
	}
}

// Each step's approval names the job, its whole policy, the commit and the span its limits give it.
func TestEachApprovalNamesTheWholePolicyAndCommit(t *testing.T) {
	w := aWorld(t, aJob())

	_ = w.call(t, fixture.Job, fixture.Commit, []byte(fixture.Commit))

	// Check every request
	for _, r := range w.asker.requests {
		var got config.Job
		err := json.Unmarshal(r.Job.Policy, &got)
		// Report a request whose policy, job, commit or span differs
		if err != nil || !cmp.Equal(aJob(), got) || r.Job.Name != fixture.Job || r.Job.Commit != fixture.Commit || r.For != 10*time.Minute {
			t.Errorf("request %+v, want the whole policy at the commit for the job's time", r)
		}
	}
}

// A denied policy runs nothing, and a denied plan leaves the apply out and its plan file gone.
func TestADeniedStepRunsNothingAfterIt(t *testing.T) {
	cases := map[approval.Step][]string{
		approval.StepPolicy: nil,
		approval.StepPlan:   {config.PlanPhase},
	}
	// Deny each step in turn
	for step, phases := range cases {
		t.Run(string(step), func(t *testing.T) {
			w := aWorld(t, aJob())
			w.asker.answers = map[approval.Step]status.Word{step: status.Denied}

			got := w.call(t, fixture.Job, fixture.Commit, []byte(fixture.Commit))

			// Require a refusal that names the denial
			if got.err == nil || !strings.Contains(got.err.Error(), jobhost.ErrDenied.Error()) || got.code == 0 {
				t.Errorf("Call() = %d, %v, want the denial", got.code, got.err)
			}
			// Require the phases before the denial alone
			if !slices.Equal(phases, w.runner.phases) {
				t.Errorf("phases run = %v, want %v", w.runner.phases, phases)
			}
			// Require the plan file gone
			if _, err := os.Stat(filepath.Join(w.runner.dir, "example.plan")); !errors.Is(err, os.ErrNotExist) && step == approval.StepPlan {
				t.Errorf("plan file stays, want it gone")
			}
		})
	}
}

// A job on a pull request runs at the head of one of the origin's pull requests, asks for its policy alone, plans, and
// hands back its log.
func TestAPullRequestJobPlansAtTheHeadOfAPullRequest(t *testing.T) {
	w := aWorld(t, aPullRequestJob())
	w.repos.origin = map[string]string{fixture.MainRef: fixture.OtherCommit, fixture.PullRef: fixture.Commit}

	got := w.call(t, fixture.OtherJob, fixture.Commit, []byte(fixture.Commit))

	// Require a run that ended well, its policy asked alone and its plan run alone
	if got.err != nil || got.code != 0 || !slices.Equal(w.steps(), []string{"policy "}) || !slices.Equal(w.runner.phases, []string{config.PlanPhase}) {
		t.Fatalf("Call() = %d, %v, steps %v, phases %v, want the policy asked and the plan run", got.code, got.err, w.steps(), w.runner.phases)
	}
	// Require the plan's log alone
	if got.log != "planned\n" || len(got.files) != 0 {
		t.Errorf("log %q, files %v, want the plan's line alone", got.log, got.files)
	}
}

// A commit other than the head of origin's main, for a job from main, or than the head of one of its pull requests,
// for a job on one, is turned away before anyone is asked.
func TestACommitOffTheJobsRefIsTurnedAway(t *testing.T) {
	cases := map[string]struct {
		j      config.Job
		origin map[string]string
		want   error
	}{
		"main elsewhere":      {aJob(), map[string]string{fixture.MainRef: fixture.OtherCommit, fixture.PullRef: fixture.Commit}, job.ErrNotMain},
		"no pull request":     {aPullRequestJob(), map[string]string{fixture.MainRef: fixture.Commit}, job.ErrUnpushed},
		"a pull request base": {aPullRequestJob(), map[string]string{"refs/pull/7/merge": fixture.Commit}, job.ErrUnpushed},
	}
	// Check every origin
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			w := aWorld(t, c.j)
			w.repos.origin = c.origin

			got := w.call(t, c.j.Name, fixture.Commit, []byte(fixture.Commit))

			// Require a refusal that names the origin, with nobody asked
			if got.err == nil || !strings.Contains(got.err.Error(), c.want.Error()) || len(w.asker.requests) != 0 {
				t.Errorf("Call() = %d, %v, asked %d, want %v before any ask", got.code, got.err, len(w.asker.requests), c.want)
			}
		})
	}
}

// What the call asks for has to name a job of the home, a project of its workspace and a commit its bundle holds.
func TestACallOutsideTheHomeIsTurnedAway(t *testing.T) {
	cases := map[string]struct {
		name, commit string
		want         error
	}{
		"an unknown job":       {fixture.AbsentName, fixture.Commit, config.ErrUnknownJob},
		"a commit unbundled":   {fixture.Job, fixture.OtherCommit, jobhost.ErrUnbundled},
		"a commit of no shape": {fixture.Job, "HEAD", jobhost.ErrUnbundled},
	}
	// Check every call
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			w := aWorld(t, aJob())

			got := w.call(t, c.name, c.commit, []byte(fixture.Commit))

			// Require the refusal, with nobody asked
			if got.err == nil || !strings.Contains(got.err.Error(), c.want.Error()) || len(w.asker.requests) != 0 {
				t.Errorf("Call() = %d, %v, want %v before any ask", got.code, got.err, c.want)
			}
		})
	}
}

// A project the home's workspace leaves out is turned away.
func TestAProjectOutsideTheWorkspaceIsTurnedAway(t *testing.T) {
	w := aWorld(t, aJob())
	_ = os.Remove(home.Workspace(w.home))

	got := w.call(t, fixture.Job, fixture.Commit, []byte(fixture.Commit))

	// Require the refusal, with nobody asked
	if got.err == nil || !strings.Contains(got.err.Error(), jobhost.ErrUnknownProject.Error()) || len(w.asker.requests) != 0 {
		t.Errorf("Call() = %d, %v, want the project turned away", got.code, got.err)
	}
}

// The host presents to the project's origin the credential it holds for the origin's host.
func TestTheOriginSeesTheCredentialOfItsHost(t *testing.T) {
	w := aWorld(t, aJob())
	cred := &job.Credential{Username: config.DefaultUsername, Password: fixture.SecretMarker}
	var asked []string
	w.credential = func(host string) *job.Credential {
		asked = append(asked, host)
		return cred
	}

	got := w.call(t, fixture.Job, fixture.Commit, []byte(fixture.Commit))

	// Require the credential of the project's host on the call to its origin
	if got.err != nil || !slices.Equal(asked, []string{fixture.Host}) || len(w.repos.creds) != 1 || w.repos.creds[0] != cred {
		t.Errorf("Call() = %v, hosts asked %v, credentials presented %v, want %s's", got.err, asked, w.repos.creds, fixture.Host)
	}
}

// A cage that asks for a job in another project of its workspace is turned away, the job running in its own project
// alone.
func TestACageAskingForAnotherProjectIsTurnedAway(t *testing.T) {
	w := aWorld(t, aJob())
	open := w.served(t, w.asker, time.Minute)
	c, _ := open()
	root, _ := os.OpenRoot(t.TempDir())
	defer root.Close()
	a := jobcall.Ask{Job: fixture.Job, Project: anotherProject, Commit: fixture.Commit, Size: int64(len(fixture.Commit))}

	_, err := jobcall.Call(t.Context(), c, a, strings.NewReader(fixture.Commit), io.Discard, root)

	// Require the refusal, with nobody asked and nothing unbundled
	if !errorNames(err, jobhost.ErrOtherProject) || len(w.asker.requests) != 0 || w.repos.bundled != nil {
		t.Errorf("Call() = %v, want %v before any ask", err, jobhost.ErrOtherProject)
	}
}

// errorNames reports whether the failure names the error in its words.
func errorNames(err, want error) bool {
	return err != nil && strings.Contains(err.Error(), want.Error())
}

// A step that fails hands the cage its exit code, with the log and the returns its apply wrote.
func TestAFailingStepHandsBackItsExitCode(t *testing.T) {
	w := aWorld(t, aJob())
	w.runner.applyErr = &job.StepError{Phase: config.ApplyPhase, Code: 3}

	got := w.call(t, fixture.Job, fixture.Commit, []byte(fixture.Commit))

	// Require the step's code, the log and the returns
	if got.code != 3 || got.log != "planned\napplied\n" || len(got.files) != 1 {
		t.Errorf("Call() = %d, %v, log %q, files %v, want exit code 3 with the log and the returns", got.code, got.err, got.log, got.files)
	}
}

// A job whose returns leave out the log hands the cage no line of it.
func TestALogLeftOutOfTheReturnsStaysOnTheHost(t *testing.T) {
	j := aJob()
	j.Returns = []string{fixture.EncryptedState}
	w := aWorld(t, j)

	got := w.call(t, fixture.Job, fixture.Commit, []byte(fixture.Commit))

	// Require the returns without the log
	if got.err != nil || got.log != "" || len(got.files) != 1 {
		t.Errorf("Call() = %d, %v, log %q, files %v, want the returns alone", got.code, got.err, got.log, got.files)
	}
}

// The bundle, the returns and the log each stay within their bound, and a call past one is turned away by name.
func TestEveryStreamKeepsToItsBound(t *testing.T) {
	cases := map[string]struct {
		bounds jobhost.Bounds
		want   error
	}{
		"bundle":  {jobhost.Bounds{Bundle: 4}, job.ErrTooLarge},
		"returns": {jobhost.Bounds{Returns: 4}, jobhost.ErrReturnsTooLarge},
		"log":     {jobhost.Bounds{Log: 4}, jobhost.ErrLogTooLarge},
	}
	// Check every bound
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			w := aWorld(t, aJob())
			w.bounds = c.bounds

			got := w.call(t, fixture.Job, fixture.Commit, []byte(fixture.Commit))

			// Require the refusal that names the bound
			if got.err == nil || !strings.Contains(got.err.Error(), c.want.Error()) || got.code == 0 {
				t.Errorf("Call() = %d, %v, want %v", got.code, got.err, c.want)
			}
		})
	}
}

// Each phase records its start and its end with the job, the commit, the plan hash and the exit code.
func TestEachPhaseLandsInTheAuditTrail(t *testing.T) {
	w := aWorld(t, aJob())

	_ = w.call(t, fixture.Job, fixture.Commit, []byte(fixture.Commit))

	var got []string
	// Read the class and activity of every event
	for line := range strings.Lines(w.events.String()) {
		// Keep the events of the job's processes
		if strings.Contains(line, `"class_uid":1007`) {
			got = append(got, eventSummary(line))
		}
	}
	want := []string{"1 plan", "2 plan 0", "1 apply", "2 apply 0"}
	// Require each phase started and ended in turn
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("process events (-want +got):\n%s", diff)
	}
}

// A returned path that climbs out of the workspace stays unwritten.
func TestCallKeepsTheReturnsInsideTheWorkspace(t *testing.T) {
	w := aWorld(t, aJob())
	w.runner.returns = []job.Return{{Path: fixture.EscapingPath, Data: []byte(fixture.SecretValue)}}

	got := w.call(t, fixture.Job, fixture.Commit, []byte(fixture.Commit))

	// Require a refusal and no file written
	if got.err == nil || len(got.files) != 0 {
		t.Errorf("Call() = %d, %v, files %v, want the path turned away", got.code, got.err, got.files)
	}
}

// eventSummary names a process event by its activity, phase and exit code, the code left out of a launch.
func eventSummary(line string) string {
	var e struct {
		ActivityID int  `json:"activity_id"`
		ExitCode   *int `json:"exit_code"`
		Unmapped   struct {
			Job struct {
				Phase string `json:"phase"`
			} `json:"job"`
		} `json:"unmapped"`
	}
	_ = json.Unmarshal([]byte(line), &e)
	out := fmt.Sprint(e.ActivityID, " ", e.Unmapped.Job.Phase)
	// Name the exit code of an end
	if e.ExitCode != nil {
		out += fmt.Sprint(" ", *e.ExitCode)
	}
	return out
}

// waiting asks like asker does, but holds each ask until its context ends, telling the test once it is asked and
// keeping the context's end.
type waiting struct {
	asked chan struct{}
	ended chan error
}

// Ask tells the test, waits for the context's end, and keeps it.
func (w *waiting) Ask(ctx context.Context, r approval.Request, _ time.Duration) (approval.Entry, error) {
	w.asked <- struct{}{}
	<-ctx.Done()
	w.ended <- ctx.Err()
	return approval.Entry{Request: r, State: status.Denied, By: approval.ByCancel}, ctx.Err()
}

// served runs a server for the world with the asker until the test ends, and hands back what opens a call to it.
func (w *world) served(t *testing.T, a approval.Asker, stall time.Duration) func() (net.Conn, <-chan struct{}) {
	t.Helper()
	s := jobhost.New(jobhost.Options{
		Home:   w.home,
		Copies: t.TempDir(),
		Repos:  w.repos,
		Runner: func(audit.Trail) jobhost.Runner { return w.runner },
		Asker:  a,
		Answer: time.Minute,
		Stall:  stall,
		Log:    slog.New(slog.NewTextHandler(&w.notes, nil)),
	})
	return func() (net.Conn, <-chan struct{}) {
		host, cage := net.Pipe()
		done := make(chan struct{})
		go func() {
			s.Handle(t.Context(), host)
			close(done)
		}()
		t.Cleanup(func() { _ = cage.Close() })
		return cage, done
	}
}

// asking sends the ask for the job at the fixture's commit with its bundle, as the cage does, and reads nothing back.
func asking(t *testing.T, c net.Conn, name string) {
	t.Helper()
	bundle := []byte(fixture.Commit)
	_ = json.NewEncoder(c).Encode(jobcall.Ask{Job: name, Project: aProject, Commit: fixture.Commit, Size: int64(len(bundle))})
	_, _ = c.Write(bundle)
}

// A cage that hangs up while an approval waits cancels the approval.
func TestACageThatHangsUpCancelsTheApproval(t *testing.T) {
	w := aWorld(t, aJob())
	a := &waiting{asked: make(chan struct{}, 1), ended: make(chan error, 1)}
	open := w.served(t, a, time.Minute)
	c, done := open()
	go asking(t, c, fixture.Job)
	<-a.asked

	_ = c.Close()

	// Require the approval's wait to end with the call, and the call to end
	select {
	case err := <-a.ended:
		<-done
		// Report a wait that ended for another reason
		if !errors.Is(err, context.Canceled) {
			t.Errorf("approval ended with %v, want it canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the approval keeps waiting after the cage hung up")
	}
}

// A second call for a job that runs already is turned away while the first one runs.
func TestASecondCallForARunningJobIsTurnedAway(t *testing.T) {
	w := aWorld(t, aJob())
	a := &waiting{asked: make(chan struct{}, 1), ended: make(chan error, 1)}
	open := w.served(t, a, time.Minute)
	first, _ := open()
	go asking(t, first, fixture.Job)
	<-a.asked
	second, _ := open()
	root, _ := os.OpenRoot(t.TempDir())
	defer root.Close()

	_, err := jobcall.Call(t.Context(), second, jobcall.Ask{Job: fixture.Job, Project: aProject, Commit: fixture.Commit, Size: int64(len(fixture.Commit))}, strings.NewReader(fixture.Commit), io.Discard, root)

	// Require the second call turned away for the run under way
	if err == nil || !strings.Contains(err.Error(), jobhost.ErrRunning.Error()) {
		t.Errorf("second Call() = %v, want %v", err, jobhost.ErrRunning)
	}
}

// A cage that stops reading ends the call once a frame waits past its stall, instead of holding the job.
func TestACageThatStopsReadingEndsTheCall(t *testing.T) {
	w := aWorld(t, aJob())
	w.runner.burst = aBurst()
	open := w.served(t, &asker{}, 50*time.Millisecond)
	c, done := open()

	asking(t, c, fixture.Job)

	// Require the call to end while the cage reads nothing, for the stall
	select {
	case <-done:
		// Report a call that ended for another reason
		if !strings.Contains(w.notes.String(), jobhost.ErrStalled.Error()) {
			t.Errorf("notes = %q, want %v", w.notes.String(), jobhost.ErrStalled)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the call keeps waiting for a cage that stopped reading")
	}
}

// A job that prints a burst of lines, far more than the host queues as frames, reaches a cage that keeps reading whole.
func TestABurstOfLogReachesAReadingCageWhole(t *testing.T) {
	w := aWorld(t, aJob())
	w.runner.burst = aBurst()

	got := w.call(t, fixture.Job, fixture.Commit, []byte(fixture.Commit))

	want := "planned\n" + strings.Join(w.runner.burst, "") + "applied\n"
	// Require every line in its order, with the call ended well
	if got.err != nil || got.log != want {
		t.Errorf("Call() = %v with %d bytes of log, want %d bytes", got.err, len(got.log), len(want))
	}
}

// An ask for a bundle of fewer than no bytes is turned away before anything is read.
func TestAnAskWithANegativeSizeIsTurnedAway(t *testing.T) {
	w := aWorld(t, aJob())
	open := w.served(t, w.asker, time.Minute)
	c, _ := open()
	root, _ := os.OpenRoot(t.TempDir())
	defer root.Close()

	_, err := jobcall.Call(t.Context(), c, jobcall.Ask{Job: fixture.Job, Project: aProject, Commit: fixture.Commit, Size: -1}, strings.NewReader(""), io.Discard, root)

	// Require the refusal, with nobody asked and nothing unbundled
	if !errorNames(err, jobhost.ErrMalformedAsk) || len(w.asker.requests) != 0 || w.repos.bundled != nil {
		t.Errorf("Call() = %v, want %v", err, jobhost.ErrMalformedAsk)
	}
}

// An ask with a field outside the ask's own is turned away.
func TestAnAskWithAnUnknownFieldIsTurnedAway(t *testing.T) {
	w := aWorld(t, aJob())
	open := w.served(t, &asker{}, time.Minute)
	c, _ := open()
	go func() {
		_, _ = io.WriteString(c, `{"job":"`+fixture.Job+`","project":"`+aProject+`","commit":"`+fixture.Commit+`","size":0,"`+fixture.AbsentName+`":true}`+"\n")
	}()

	var end struct {
		Exit  *int   `json:"exit"`
		Error string `json:"error"`
	}
	err := json.NewDecoder(c).Decode(&end)

	// Require the call ended with a failure that names the field
	if err != nil || end.Exit == nil || *end.Exit == 0 || !strings.Contains(end.Error, fixture.AbsentName) || len(w.asker.requests) != 0 {
		t.Errorf("end = %+v, %v, want the ask turned away by its unknown field", end, err)
	}
}

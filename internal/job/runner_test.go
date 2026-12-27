//go:build unix

package job_test

import (
	"archive/tar"
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/certtest"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/job"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/sockettest"
	"github.com/agentic-software-engineers/o3s/internal/sops"
)

// container is what one fake container saw: its arguments, the files it took on stdin, and the folder its sockets lie
// in.
type container struct {
	args    []string
	files   map[string][]byte
	sockets string
}

// arg hands back the value that follows a flag among the container's arguments, empty where the flag is missing.
func (c container) arg(flag string) string {
	i := slices.Index(c.args, flag)
	// Report a flag the arguments lack
	if i < 0 || i+1 >= len(c.args) {
		return ""
	}
	return c.args[i+1]
}

// env reads the job's variables the container took, by their names.
func (c container) env() map[string]string {
	out := map[string]string{}
	// Read every entry, each ended by a NUL
	for entry := range strings.SplitSeq(strings.TrimSuffix(string(c.files["o3s/env"]), "\x00"), "\x00") {
		name, value, _ := strings.Cut(entry, "=")
		out[name] = value
	}
	return out
}

// list reads a NUL-separated list the container took.
func (c container) list(name string) []string {
	text := strings.TrimSuffix(string(c.files[name]), "\x00")
	// Read an empty list as none
	if text == "" {
		return nil
	}
	return strings.Split(text, "\x00")
}

// behavior is what a fake container does: it writes its log, hands back files, and ends with an exit code.
type behavior func(ctx context.Context, c container, log io.Writer) (map[string][]byte, int)

// exitCode is the failure of a docker run whose container ended with a code other than zero.
type exitCode int

// Error names the code.
func (e exitCode) Error() string { return fmt.Sprintf("exit status %d", int(e)) }

// ExitCode hands back the code.
func (e exitCode) ExitCode() int { return int(e) }

// fakeDocker is a transport whose Docker runs every container with the behavior of its phase, offering the real
// sockets of the host's transport.
type fakeDocker struct {
	job.Host
	mu     sync.Mutex
	built  []string
	runs   []container
	killed []string
	do     map[string]behavior
	info   string
}

// newFake makes a fake transport whose containers do what the behaviors of their phases say.
func newFake(t *testing.T, do map[string]behavior) *fakeDocker {
	t.Helper()
	return &fakeDocker{Sockets: sockettest.Dir(t), do: do}
}

// Build records the image it builds.
func (f *fakeDocker) Build(_ context.Context, img job.Image, _ io.Writer) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.built = append(f.built, img.Tag)
	return nil
}

// Docker answers an image inspect by the images built, records a kill, and runs a container by its phase's behavior.
func (f *fakeDocker) Docker(ctx context.Context, args []string, in io.Reader, out, errOut io.Writer) error {
	// Answer each command in its own way
	switch args[0] {
	case "image":
		f.mu.Lock()
		defer f.mu.Unlock()
		// Report an image the fake has yet to build
		if !slices.Contains(f.built, args[len(args)-1]) {
			return exitCode(1)
		}
		_, _ = io.WriteString(out, imageID(args[len(args)-1])+"\n")
		return nil
	case "info":
		info := f.info
		// Report every limit enforced unless the test says otherwise
		if info == "" {
			info = `{"cpus":true,"memory":true,"pids":true}`
		}
		_, _ = io.WriteString(out, info+"\n")
		return nil
	case "kill":
		f.mu.Lock()
		defer f.mu.Unlock()
		f.killed = append(f.killed, args[len(args)-1])
		return nil
	case "run":
		return f.run(ctx, args, in, out, errOut)
	}
	return fmt.Errorf("fake docker: %v", args)
}

// run takes a container's files from its input, runs its phase's behavior, and writes the files it hands back.
func (f *fakeDocker) run(ctx context.Context, args []string, in io.Reader, out, errOut io.Writer) error {
	c := container{args: args, files: map[string][]byte{}}
	tr := tar.NewReader(in)
	// Read every file the container takes
	for {
		h, err := tr.Next()
		// Stop at the input's end
		if err != nil {
			break
		}
		data, _ := io.ReadAll(tr)
		c.files[h.Name] = data
	}
	// Find the folder of the sockets the container mounts
	for _, a := range args {
		// Take the source of the mount at the sockets' place
		if strings.HasSuffix(a, ",dst=/run/o3s,readonly") {
			c.sockets = strings.TrimSuffix(strings.TrimPrefix(a, "type=bind,src="), ",dst=/run/o3s,readonly")
		}
	}
	f.mu.Lock()
	f.runs = append(f.runs, c)
	f.mu.Unlock()
	phase := c.list("o3s/steps")[0]
	files, code := f.do[phase](ctx, c, errOut)
	tw := tar.NewWriter(out)
	// Hand back every entry the behavior wrote, a folder by its closing slash and a link by its target
	for name, data := range files {
		target, isLink := strings.CutPrefix(string(data), linkTo)
		// Write each kind of entry in its own way
		switch {
		case strings.HasSuffix(name, "/"):
			_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Typeflag: tar.TypeDir})
		case isLink:
			_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0o777, Typeflag: tar.TypeSymlink, Linkname: target})
		default:
			_ = tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(data)), Typeflag: tar.TypeReg})
			_, _ = tw.Write(data)
		}
	}
	_ = tw.Close()
	// Report the container's code
	if code != 0 {
		return exitCode(code)
	}
	return nil
}

// The sops values a home keeps open a job's secrets files, so a runner takes them as its decrypter.
var _ job.Decrypter = sops.Values{}

// fakeDecrypter opens every file to the same values, recording each key and file it was asked for.
type fakeDecrypter struct {
	values map[string]string
	asked  []string
}

// Decrypt records the key and the file's path, and hands back the values.
func (d *fakeDecrypter) Decrypt(_ context.Context, key, name string, _ []byte) (map[string]string, error) {
	d.asked = append(d.asked, key+" "+name)
	return d.values, nil
}

// fakeProviders hands back one folder for every source, and keeps the policy each mirror was readied for and the count
// of mirrors released.
type fakeProviders struct {
	dir      string
	jobs     *[]config.Job
	released *int
}

// Mirror keeps the policy and hands back the folder with a release that counts itself.
func (p fakeProviders) Mirror(_ context.Context, _ job.Source, j config.Job) (string, func(), error) {
	*p.jobs = append(*p.jobs, j)
	return p.dir, func() { *p.released++ }, nil
}

// linkTo starts the content of an entry a fake container hands back as a link, followed by the link's target.
const linkTo = "link:"

// The plan's file and the state the apply writes.
const (
	planContent  = "plan"
	stateContent = "state"
)

// plans writes the plan file as the plan steps would.
func plans(context.Context, container, io.Writer) (map[string][]byte, int) {
	return map[string][]byte{fixture.PlanFile: []byte(planContent)}, 0
}

// applies writes the state as the apply steps would.
func applies(context.Context, container, io.Writer) (map[string][]byte, int) {
	return map[string][]byte{fixture.EncryptedState: []byte(stateContent)}, 0
}

// aRunJob is a job that plans and applies, reaching one host with one secret, and decrypting one file of the checkout.
func aRunJob() config.Job {
	return config.Job{
		Name:     fixture.Job,
		Project:  fixture.Project,
		From:     config.FromMain,
		Approve:  []string{config.ApprovePolicy, config.ApprovePlan},
		Features: []string{fixture.Feature},
		Dir:      fixture.JobDir,
		Plan:     []string{fixture.PlanStep},
		PlanFile: fixture.PlanFile,
		Apply:    []string{fixture.ApplyStep},
		Limits:   config.JobLimits{Time: fixture.JobTime, CPUs: fixture.JobCPUs, Memory: fixture.JobMemory, PIDs: fixture.JobPIDs},
		Keys:     []config.JobKey{{Name: fixture.AgeKey, Decrypts: []string{fixture.SecretsFile}}},
		Secrets:  []config.JobSecret{{Name: fixture.Secret, Host: fixture.Host}},
		Plain:    []string{fixture.PlainName},
		Hosts:    []config.JobHost{{Name: fixture.Host, Ports: []int{fixture.Port}}},
		Returns:  []string{fixture.EncryptedState, config.ReturnLog},
	}
}

// setup is a runner over a fake transport, with the source it runs on and the decrypter it asks.
type setup struct {
	runner    *job.Runner
	fake      *fakeDocker
	src       job.Source
	decrypter *fakeDecrypter
	state     string
	opts      job.Options
}

// newSetup makes a runner over a fake transport whose containers plan and apply as the behaviors say, on a checkout
// that holds the secrets file and a lock file, in a home that installs the job's feature.
func newSetup(t *testing.T, do map[string]behavior) setup {
	t.Helper()
	repo, commit := commitFiles(t, map[string]string{fixture.SecretsFile: fixture.Job, fixture.LockFile: fixture.Job})
	home := t.TempDir()
	path := filepath.Join(home, ".devcontainer", "devcontainer.json")
	_ = os.MkdirAll(filepath.Dir(path), 0o750)
	_ = os.WriteFile(path, []byte(`{"features": {"`+featureID(fixture.Feature)+`": {}}}`), 0o600)
	ca, _ := certtest.CA(t)
	fake := newFake(t, do)
	dec := &fakeDecrypter{values: map[string]string{fixture.Secret: fixture.TokenValue, fixture.PlainName: fixture.SecretValue}}
	state := t.TempDir()
	o := job.Options{
		Home: home, State: state, Transport: fake, Repos: job.Git{}, Decrypter: dec,
		CageImage: cageRef, BridgeImage: bridgeRef, CA: &ca, MarkerKey: fixture.MarkerKey,
		Env: []string{"HTTPS_PROXY=" + fixture.JobProxy}, Trust: []string{"SSL_CERT_FILE"},
	}
	return setup{runner: job.New(o), fake: fake, src: sourceOf(t, repo, commit), decrypter: dec, state: state, opts: o}
}

// withSteps hands back the behaviors keyed by the first step of each phase.
func withSteps(plan, apply behavior) map[string]behavior {
	return map[string]behavior{fixture.PlanStep: plan, fixture.ApplyStep: apply}
}

// A plan runs in a fresh container that is removed once it ends, under the job's limits, with no network, volume or
// restart, its sockets mounted read-only.
func TestPlanRunsInAFreshBoundedContainer(t *testing.T) {
	s := newSetup(t, withSteps(plans, applies))

	_, err := s.runner.Plan(t.Context(), aRunJob(), s.src, io.Discard)

	// Stop when the plan fails
	if err != nil || len(s.fake.runs) != 1 {
		t.Fatalf("Plan = %v with %d containers, want nil and one", err, len(s.fake.runs))
	}
	c := s.fake.runs[0]
	args := strings.Join(c.args, " ")
	// Require the removal, the limits and no network
	for _, want := range []string{"--rm", "--network none", "--cpus 2", "--memory 1024m", "--memory-swap 1024m", "--pids-limit 256", "--cap-drop ALL"} {
		// Name a flag the container lacks
		if !strings.Contains(args, want) {
			t.Errorf("docker %s lacks %s", args, want)
		}
	}
	// Require no volume and no restart
	for _, banned := range []string{"-v ", "--volume", "--restart", "type=volume"} {
		// Name a flag the container carries
		if strings.Contains(args, banned) {
			t.Errorf("docker %s carries %s", args, banned)
		}
	}
	// Require the sockets mounted read-only
	if c.sockets == "" {
		t.Errorf("docker %s mounts no sockets read-only", args)
	}
}

// A container takes the checkout of the approved commit and the steps of its own phase, in order.
func TestPlanTakesTheCheckoutAndItsOwnSteps(t *testing.T) {
	s := newSetup(t, withSteps(plans, applies))
	j := aRunJob()
	j.Plan = []string{fixture.PlanStep, fixture.InitStep}

	_, _ = s.runner.Plan(t.Context(), j, s.src, io.Discard)

	c := s.fake.runs[0]
	// Require the checkout and the plan's steps
	if string(c.files["src/"+fixture.LockFile]) != fixture.Job || !slices.Equal(c.list("o3s/steps"), j.Plan) {
		t.Errorf("container took %s = %q and steps %q, want the checkout and %q", fixture.LockFile, c.files["src/"+fixture.LockFile], c.list("o3s/steps"), j.Plan)
	}
}

// A container runs its steps in the job's folder, and in the checkout's root where the job names none.
func TestRunRunsTheStepsInTheJobsFolder(t *testing.T) {
	cases := map[string]string{fixture.JobDir: fixture.JobDir, "": "."}
	// Run a job with each folder
	for dir, want := range cases {
		t.Run("dir "+dir, func(t *testing.T) {
			s := newSetup(t, withSteps(plans, applies))
			j := aRunJob()
			j.Dir = dir

			_, _ = s.runner.Plan(t.Context(), j, s.src, io.Discard)

			got := string(s.fake.runs[0].files["o3s/dir"])
			// Require the folder the steps run in
			if got != want {
				t.Errorf("container took o3s/dir %q, want %q", got, want)
			}
		})
	}
}

// The plan file stays on the host under its hash, and the plan hands back nothing else.
func TestPlanKeepsThePlanFileOnTheHostByItsHash(t *testing.T) {
	s := newSetup(t, withSteps(plans, applies))

	plan, err := s.runner.Plan(t.Context(), aRunJob(), s.src, io.Discard)

	sum := sha256.Sum256([]byte(planContent))
	data, readErr := os.ReadFile(plan.Path)
	// Require the hash of the plan, and the file on the host
	if err != nil || plan.Hash != "sha256:"+hex.EncodeToString(sum[:]) || readErr != nil || string(data) != planContent || !strings.HasPrefix(plan.Path, s.state) {
		t.Errorf("Plan = %+v, %v, file %q %v, want the plan's hash and its file in %s", plan, err, data, readErr, s.state)
	}
}

// Plan steps that write no plan file fail the plan.
func TestPlanFailsWithoutAPlanFile(t *testing.T) {
	none := func(context.Context, container, io.Writer) (map[string][]byte, int) { return nil, 0 }
	s := newSetup(t, withSteps(none, applies))

	_, err := s.runner.Plan(t.Context(), aRunJob(), s.src, io.Discard)

	// Require the missing plan named
	if !errors.Is(err, job.ErrNoPlan) {
		t.Errorf("Plan = %v, want %v", err, job.ErrNoPlan)
	}
}

// A failing plan step fails the plan with its exit code.
func TestPlanFailsWithTheStepsExitCode(t *testing.T) {
	fails := func(context.Context, container, io.Writer) (map[string][]byte, int) { return nil, 3 }
	s := newSetup(t, withSteps(fails, applies))

	_, err := s.runner.Plan(t.Context(), aRunJob(), s.src, io.Discard)

	var step *job.StepError
	// Require the step's code
	if !errors.As(err, &step) || step.Code != 3 {
		t.Errorf("Plan = %v, want a step error with code 3", err)
	}
}

// The apply takes exactly the approved plan file in a second fresh container, and hands back the returns it writes.
func TestApplyTakesTheApprovedPlanAndHandsBackTheReturns(t *testing.T) {
	s := newSetup(t, withSteps(plans, applies))
	plan, err := s.runner.Plan(t.Context(), aRunJob(), s.src, io.Discard)
	// Stop when the plan fails
	if err != nil {
		t.Fatalf("Setup: Plan = %v", err)
	}

	returns, err := s.runner.Apply(t.Context(), aRunJob(), plan, io.Discard)

	c := s.fake.runs[1]
	want := []job.Return{{Path: fixture.EncryptedState, Data: []byte(stateContent)}}
	// Require the plan file in the apply's checkout, and the state back
	if err != nil || len(s.fake.runs) != 2 || string(c.files["src/"+fixture.PlanFile]) != planContent || !slices.EqualFunc(returns, want, sameReturn) {
		t.Errorf("Apply = %v, %v with plan %q in %d containers, want %v and the plan in a second", returns, err, c.files["src/"+fixture.PlanFile], len(s.fake.runs), want)
	}
}

// A plan carries the commit it ran on and the hash of the job's policy, so the apply runs on what the user approved.
func TestPlanTiesThePlanToItsCommitAndPolicy(t *testing.T) {
	s := newSetup(t, withSteps(plans, applies))

	plan, err := s.runner.Plan(t.Context(), aRunJob(), s.src, io.Discard)

	// Require the plan's commit and a policy hash
	if err != nil || plan.Source != s.src || !strings.HasPrefix(plan.Policy, "sha256:") {
		t.Errorf("Plan = %+v, %v, want the source %s and a policy hash", plan, err, s.src.Commit())
	}
}

// The apply checks out the commit the plan ran on.
func TestApplyChecksOutThePlansCommit(t *testing.T) {
	s := newSetup(t, withSteps(plans, applies))
	plan, err := s.runner.Plan(t.Context(), aRunJob(), s.src, io.Discard)
	// Stop when the plan fails
	if err != nil {
		t.Fatalf("Setup: Plan = %v", err)
	}
	repo, commit := commitFiles(t, map[string]string{fixture.SecretsFile: fixture.Job, fixture.LockFile: fixture.OtherJob})
	plan.Source = sourceOf(t, repo, commit)

	_, _ = s.runner.Apply(t.Context(), aRunJob(), plan, io.Discard)

	got := string(s.fake.runs[1].files["src/"+fixture.LockFile])
	// Require the checkout of the plan's commit
	if got != fixture.OtherJob {
		t.Errorf("apply took %s = %q, want the plan's commit with %q", fixture.LockFile, got, fixture.OtherJob)
	}
}

// A policy that changed since the plan runs no apply.
func TestApplyTurnsAwayAChangedPolicy(t *testing.T) {
	s := newSetup(t, withSteps(plans, applies))
	plan, _ := s.runner.Plan(t.Context(), aRunJob(), s.src, io.Discard)
	j := aRunJob()
	j.Apply = append(j.Apply, fixture.InitStep)

	_, err := s.runner.Apply(t.Context(), j, plan, io.Discard)

	// Require the changed policy named, and no second container
	if !errors.Is(err, job.ErrPolicyChanged) || len(s.fake.runs) != 1 {
		t.Errorf("Apply = %v with %d containers, want %v and one", err, len(s.fake.runs), job.ErrPolicyChanged)
	}
}

// sameReturn reports whether two returns hold the same file.
func sameReturn(a, b job.Return) bool {
	return a.Path == b.Path && bytes.Equal(a.Data, b.Data)
}

// A plan file whose hash differs from the approved one runs no apply.
func TestApplyTurnsAwayAChangedPlan(t *testing.T) {
	s := newSetup(t, withSteps(plans, applies))
	plan, _ := s.runner.Plan(t.Context(), aRunJob(), s.src, io.Discard)
	_ = os.WriteFile(plan.Path, []byte(fixture.OtherJob), 0o600)

	_, err := s.runner.Apply(t.Context(), aRunJob(), plan, io.Discard)

	// Require the changed plan named, and no second container
	if !errors.Is(err, job.ErrPlanChanged) || len(s.fake.runs) != 1 {
		t.Errorf("Apply = %v with %d containers, want %v and one", err, len(s.fake.runs), job.ErrPlanChanged)
	}
}

// A job from a pull request plans alone.
func TestApplyTurnsAwayAPullRequestsJob(t *testing.T) {
	s := newSetup(t, withSteps(plans, applies))
	j := aRunJob()
	j.From, j.Apply = config.FromPullRequest, nil
	plan, _ := s.runner.Plan(t.Context(), j, s.src, io.Discard)

	_, err := s.runner.Apply(t.Context(), j, plan, io.Discard)

	// Require the apply refused before any container
	if err == nil || len(s.fake.runs) != 1 {
		t.Errorf("Apply = %v with %d containers, want a refusal and one", err, len(s.fake.runs))
	}
}

// A failing apply still hands back the returns it wrote, with its exit code.
func TestApplyHandsBackTheReturnsOfAFailingStep(t *testing.T) {
	failsWithState := func(ctx context.Context, c container, log io.Writer) (map[string][]byte, int) {
		files, _ := applies(ctx, c, log)
		return files, 4
	}
	s := newSetup(t, withSteps(plans, failsWithState))
	plan, _ := s.runner.Plan(t.Context(), aRunJob(), s.src, io.Discard)

	returns, err := s.runner.Apply(t.Context(), aRunJob(), plan, io.Discard)

	var step *job.StepError
	// Require the state back and the step's code
	if !errors.As(err, &step) || step.Code != 4 || len(returns) != 1 {
		t.Errorf("Apply = %v, %v, want the state and code 4", returns, err)
	}
}

// A container that hands back a file outside the returns fails the job, and the file stays out.
func TestApplyTurnsAwayAFileOutsideTheReturns(t *testing.T) {
	extra := func(context.Context, container, io.Writer) (map[string][]byte, int) {
		return map[string][]byte{fixture.EncryptedState: []byte(stateContent), fixture.LockFile: []byte(fixture.Job)}, 0
	}
	s := newSetup(t, withSteps(plans, extra))
	plan, _ := s.runner.Plan(t.Context(), aRunJob(), s.src, io.Discard)

	returns, err := s.runner.Apply(t.Context(), aRunJob(), plan, io.Discard)

	// Require a failure that names the file, and nothing handed back
	if err == nil || !strings.Contains(err.Error(), fixture.LockFile) || len(returns) != 0 {
		t.Errorf("Apply = %v, %v, want a failure naming %s and nothing back", returns, err, fixture.LockFile)
	}
}

// A secret reaches the container as its own marker, and a plain value as itself, each decrypted on the host with the job's
// key, which stays there.
func TestRunHandsTheContainerMarkersAndPlainValuesAlone(t *testing.T) {
	s := newSetup(t, withSteps(plans, applies))

	_, _ = s.runner.Plan(t.Context(), aRunJob(), s.src, io.Discard)

	env := s.fake.runs[0].env()
	whole := fmt.Sprint(s.fake.runs[0].files)
	// Require the marker, the plain value, the key asked on the host, and the secret's value nowhere
	if env[fixture.Secret] != fixture.SecretMarker || env[fixture.PlainName] != fixture.SecretValue || strings.Contains(whole, fixture.TokenValue) || !slices.Equal(s.decrypter.asked, []string{fixture.AgeKey + " " + fixture.SecretsFile}) {
		t.Errorf("env %v, decrypter asked %q, want the marker, the plain value, %s %s, and no secret", env, s.decrypter.asked, fixture.AgeKey, fixture.SecretsFile)
	}
}

// A value the policy names that the decrypted files lack fails the job before any container, naming it.
func TestRunTurnsAwayAValueTheFilesLack(t *testing.T) {
	s := newSetup(t, withSteps(plans, applies))
	s.decrypter.values = map[string]string{fixture.Secret: fixture.TokenValue}

	_, err := s.runner.Plan(t.Context(), aRunJob(), s.src, io.Discard)

	// Require the missing value named, and no container
	if err == nil || !strings.Contains(err.Error(), fixture.PlainName) || len(s.fake.runs) != 0 {
		t.Errorf("Plan = %v with %d containers, want a failure naming %s and none", err, len(s.fake.runs), fixture.PlainName)
	}
}

// The container's variables point its tools at the proxy, and at a bundle that trusts the proxy's CA.
func TestRunPointsTheContainerAtTheProxyAndItsCA(t *testing.T) {
	s := newSetup(t, withSteps(plans, applies))

	_, _ = s.runner.Plan(t.Context(), aRunJob(), s.src, io.Discard)

	c := s.fake.runs[0]
	env := c.env()
	// Require the proxy, the bundle and the CA
	if env["HTTPS_PROXY"] == "" || !strings.HasSuffix(env["SSL_CERT_FILE"], "/o3s/ca.pem") || !bytes.Contains(c.files["o3s/ca.crt"], []byte("BEGIN CERTIFICATE")) {
		t.Errorf("env %v with CA %q, want the proxy, the bundle and the CA", env, c.files["o3s/ca.crt"])
	}
}

// The job's feature the home lacks fails the job before any container.
func TestRunTurnsAwayAFeatureTheHomeLacks(t *testing.T) {
	s := newSetup(t, withSteps(plans, applies))
	j := aRunJob()
	j.Features = []string{fixture.ThirdFeature}

	_, err := s.runner.Plan(t.Context(), j, s.src, io.Discard)

	// Require the feature named, and no container
	if !errors.Is(err, job.ErrUnknownFeature) || len(s.fake.runs) != 0 {
		t.Errorf("Plan = %v with %d containers, want %v and none", err, len(s.fake.runs), job.ErrUnknownFeature)
	}
}

// The image builds once, and each later container takes it from the Docker's cache.
func TestRunBuildsTheImageOnce(t *testing.T) {
	s := newSetup(t, withSteps(plans, applies))

	plan, _ := s.runner.Plan(t.Context(), aRunJob(), s.src, io.Discard)
	_, _ = s.runner.Apply(t.Context(), aRunJob(), plan, io.Discard)

	image := s.fake.runs[1].args[len(s.fake.runs[1].args)-4]
	// Require one build, and both containers on the ID it made rather than its tag
	if len(s.fake.built) != 1 || !strings.HasPrefix(s.fake.built[0], job.ImageName+":") || image != imageID(s.fake.built[0]) {
		t.Errorf("built %q, containers ran %s, want one build and its ID", s.fake.built, image)
	}
}

// imageID is the ID the fake Docker gives the image it built under a tag.
func imageID(tag string) string {
	sum := sha256.Sum256([]byte(tag))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// A container that outlives the deadline is killed, and the job fails on its deadline.
func TestRunKillsAContainerPastItsDeadline(t *testing.T) {
	hangs := func(ctx context.Context, _ container, _ io.Writer) (map[string][]byte, int) {
		<-ctx.Done()
		return nil, 137
	}
	s := newSetup(t, withSteps(hangs, applies))
	j := aRunJob()
	j.Limits.Time = "50ms"

	_, err := s.runner.Plan(t.Context(), j, s.src, io.Discard)

	name := s.fake.runs[0].arg("--name")
	// Require the deadline named, and the container killed by its name
	if !errors.Is(err, job.ErrDeadline) || !slices.Contains(s.fake.killed, name) {
		t.Errorf("Plan = %v, killed %q, want %v and %s killed", err, s.fake.killed, job.ErrDeadline, name)
	}
}

// The log reaches the caller with every plain value masked.
func TestRunMasksThePlainValuesInTheLog(t *testing.T) {
	echoes := func(ctx context.Context, c container, log io.Writer) (map[string][]byte, int) {
		_, _ = io.WriteString(log, "passphrase "+c.env()[fixture.PlainName]+"\n")
		return plans(ctx, c, log)
	}
	s := newSetup(t, withSteps(echoes, applies))
	var log bytes.Buffer

	_, _ = s.runner.Plan(t.Context(), aRunJob(), s.src, &log)

	// Require the value masked, and its name in its place
	if strings.Contains(log.String(), fixture.SecretValue) || !strings.Contains(log.String(), fixture.PlainName) {
		t.Errorf("log %q, want %s masked by its name", log.String(), fixture.SecretValue)
	}
}

// The providers' mirror reaches the container read-only, named in the tools' CLI config variable.
func TestRunMountsTheProvidersReadOnly(t *testing.T) {
	s := newSetup(t, withSteps(plans, applies))
	dir := t.TempDir()
	o := s.opts
	var jobs []config.Job
	o.Providers = fakeProviders{dir: dir, jobs: &jobs, released: new(int)}
	r := job.New(o)

	_, _ = r.Plan(t.Context(), aRunJob(), s.src, io.Discard)

	// Require the mirror readied for the job's own policy, which names its folder and its hosts
	if len(jobs) != 1 || jobs[0].Dir != fixture.JobDir || jobs[0].Name != fixture.Job {
		t.Fatalf("Mirror got %+v, want the job's policy once", jobs)
	}
	c := s.fake.runs[0]
	mount := "type=bind,src=" + dir + ",dst=" + job.ProvidersDir + ",readonly"
	// Require the mirror read-only and its config named
	if !slices.Contains(c.args, mount) || c.env()["TF_CLI_CONFIG_FILE"] != job.ProvidersDir+"/"+job.ProvidersConfig {
		t.Errorf("docker %q with env %v, want %s and its config", c.args, c.env(), mount)
	}
}

// The providers' mirror stays held while the container runs, and the runner releases it once the container ends.
func TestRunReleasesTheProvidersOnceTheContainerEnds(t *testing.T) {
	var released, during int
	holds := func(context.Context, container, io.Writer) (map[string][]byte, int) {
		during = released
		return map[string][]byte{fixture.PlanFile: []byte(planContent)}, 0
	}
	s := newSetup(t, withSteps(holds, applies))
	o := s.opts
	var jobs []config.Job
	o.Providers = fakeProviders{dir: t.TempDir(), jobs: &jobs, released: &released}
	r := job.New(o)

	_, _ = r.Plan(t.Context(), aRunJob(), s.src, io.Discard)

	// Require the mirror held through the container and released once after it
	if during != 0 || released != 1 {
		t.Errorf("released %d during the container and %d after, want 0 and 1", during, released)
	}
}

// A container reaches the job's hosts through its sockets, and every other host is refused.
func TestRunRefusesEveryHostOutsideTheJob(t *testing.T) {
	var status int
	asks := func(ctx context.Context, c container, log io.Writer) (map[string][]byte, int) {
		var d net.Dialer
		conn, err := d.DialContext(ctx, "unix", filepath.Join(c.sockets, relay.SocketName(relay.Proxy)))
		// Report a socket out of reach
		if err != nil {
			return nil, 1
		}
		defer conn.Close()
		_, _ = fmt.Fprintf(conn, "CONNECT %s:%d HTTP/1.1\r\nHost: %s:%d\r\n\r\n", fixture.OtherHost, fixture.Port, fixture.OtherHost, fixture.Port)
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
		// Report an answer that fails to read
		if err != nil {
			return nil, 1
		}
		_ = resp.Body.Close()
		status = resp.StatusCode
		return plans(ctx, c, log)
	}
	s := newSetup(t, withSteps(asks, applies))

	_, err := s.runner.Plan(t.Context(), aRunJob(), s.src, io.Discard)

	// Require the other host refused
	if err != nil || status != http.StatusForbidden {
		t.Errorf("Plan = %v, CONNECT %s answered %d, want nil and %d", err, fixture.OtherHost, status, http.StatusForbidden)
	}
}

// A Docker that leaves one of the job's limits unenforced runs no container, naming the limit.
func TestRunTurnsAwayADockerThatLeavesALimitUnenforced(t *testing.T) {
	s := newSetup(t, withSteps(plans, applies))
	s.fake.info = `{"cpus":true,"memory":false,"pids":true}`

	_, err := s.runner.Plan(t.Context(), aRunJob(), s.src, io.Discard)

	// Require the limit named, and no container
	if !errors.Is(err, job.ErrUnbounded) || !strings.Contains(err.Error(), "memory") || len(s.fake.runs) != 0 {
		t.Errorf("Plan = %v with %d containers, want %v naming memory and none", err, len(s.fake.runs), job.ErrUnbounded)
	}
}

// A return that turns out to be a folder fails the job, naming it, and nothing is handed back.
func TestApplyTurnsAwayAReturnThatIsAFolder(t *testing.T) {
	folder := func(context.Context, container, io.Writer) (map[string][]byte, int) {
		return map[string][]byte{fixture.EncryptedState + "/": nil}, 0
	}
	s := newSetup(t, withSteps(plans, folder))
	plan, _ := s.runner.Plan(t.Context(), aRunJob(), s.src, io.Discard)

	returns, err := s.runner.Apply(t.Context(), aRunJob(), plan, io.Discard)

	// Require a failure that names the return, and nothing back
	if !errors.Is(err, job.ErrNotAFile) || !strings.Contains(err.Error(), fixture.EncryptedState) || len(returns) != 0 {
		t.Errorf("Apply = %v, %v, want %v naming %s and nothing back", returns, err, job.ErrNotAFile, fixture.EncryptedState)
	}
}

// A return that turns out to be a link fails the job, naming it, and nothing is handed back.
func TestApplyTurnsAwayAReturnThatIsALink(t *testing.T) {
	link := func(context.Context, container, io.Writer) (map[string][]byte, int) {
		return map[string][]byte{fixture.EncryptedState: []byte(linkTo + fixture.SecretsFile)}, 0
	}
	s := newSetup(t, withSteps(plans, link))
	plan, _ := s.runner.Plan(t.Context(), aRunJob(), s.src, io.Discard)

	returns, err := s.runner.Apply(t.Context(), aRunJob(), plan, io.Discard)

	// Require a failure that names the return, and nothing back
	if !errors.Is(err, job.ErrNotAFile) || !strings.Contains(err.Error(), fixture.EncryptedState) || len(returns) != 0 {
		t.Errorf("Apply = %v, %v, want %v naming %s and nothing back", returns, err, job.ErrNotAFile, fixture.EncryptedState)
	}
}

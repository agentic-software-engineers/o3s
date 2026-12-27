package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/project"
	"github.com/agentic-software-engineers/o3s/internal/size"
)

// ErrUnknownJob marks a job the settings lack.
var ErrUnknownJob = errors.New("unknown job")

// The refs a job runs from: main, or the head of a pull request.
const (
	FromMain        = "main"
	FromPullRequest = "pull-request"
)

// What the user sees and approves before a job runs: its whole policy, and the plan its plan steps write.
const (
	ApprovePlan   = "plan"
	ApprovePolicy = "policy"
)

// The phases of a job, each in a fresh container of its own: the plan, and the apply of the approved plan.
const (
	PlanPhase  = "plan"
	ApplyPhase = "apply"
)

// ReturnLog is the return that hands the job's redacted log back to the cage.
const ReturnLog = "log"

var (
	// jobName matches a job's name, lowercase words joined by dashes.
	jobName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	// froms lists the refs a job runs from.
	froms = []string{FromMain, FromPullRequest}
	// approvals lists what a job asks the user to approve.
	approvals = []string{ApprovePlan, ApprovePolicy}
	// jobPhases lists the phases a job's secret binds in.
	jobPhases = []string{PlanPhase, ApplyPhase}
)

// Job is a host job's policy: what it runs, from which ref, with which features and limits, and what it reaches,
// decrypts and hands back. The policy lives in the home's settings on the host, out of the cage's reach.
type Job struct {
	// Name is how the cage asks for the job.
	Name string `json:"name"`
	// Project is the project the job runs in, by its host, owner and name, whose read-only copy and origin the job's
	// source comes from.
	Project string `json:"project"`
	// From is the ref the job runs from: main, or the head of a pull request for a job that plans alone.
	From string `json:"from"`
	// Approve lists what the user sees and approves before the job runs: its policy, and its plan.
	Approve []string `json:"approve"`
	// Features lists the dev container features the job's image installs over the cage image.
	Features []string `json:"features,omitempty"`
	// Dir is the folder of the checkout the steps of both phases run in, relative to the checkout, and its root where
	// it is empty. The host reads the providers' lock file of this folder.
	Dir string `json:"dir,omitempty"`
	// Plan lists the commands that write the plan, run in order in one fresh container.
	Plan []string `json:"plan"`
	// PlanFile is where the plan steps write the plan, relative to the checkout, which stays on the host.
	PlanFile string `json:"planFile"`
	// Apply lists the commands that apply the approved plan, run in order in a second fresh container.
	Apply []string `json:"apply,omitempty"`
	// Limits bound each of the job's containers.
	Limits JobLimits `json:"limits"`
	// Keys lists the keys on the host that decrypt files of the checkout for the job.
	Keys []JobKey `json:"keys,omitempty"`
	// Secrets lists the secrets the proxy swaps in for the job, each bound to one host in its phases.
	Secrets []JobSecret `json:"secrets,omitempty"`
	// Plain lists the values the job receives in plain form, which reach no host.
	Plain []string `json:"plain,omitempty"`
	// Hosts lists every host the job's containers may reach, every other destination blocked.
	Hosts []JobHost `json:"hosts,omitempty"`
	// Providers lists the hosts the host fetches the job's providers from over HTTPS, its registries and their
	// downloads, and none where it is empty. The containers read the providers from a read-only mirror and reach none
	// of these hosts.
	Providers []string `json:"providers,omitempty"`
	// Returns lists the files the job hands back to the cage from the checkout, and log for its redacted log.
	Returns []string `json:"returns,omitempty"`
}

// JobLimits bound each of a job's containers: a deadline, processors, memory and processes.
type JobLimits struct {
	// Time is how long a container may run before its deadline stops it, as a duration like 10m.
	Time string `json:"time"`
	// CPUs is how many processors a container may use.
	CPUs int `json:"cpus"`
	// Memory is how much memory a container may use, in whole MiB or GiB.
	Memory string `json:"memory"`
	// PIDs is how many processes a container may hold at once.
	PIDs int `json:"pids"`
}

// JobKey is a key on the host that decrypts files of a job's checkout, and stays on the host.
type JobKey struct {
	// Name names the key on the host.
	Name string `json:"name"`
	// Decrypts lists the files the key decrypts, relative to the checkout.
	Decrypts []string `json:"decrypts"`
}

// JobSecret is a secret the proxy swaps in for a job toward one host, under the binding rules of a host's secret, in
// the phases it names.
type JobSecret struct {
	Binding
	// Host is the host the secret travels to, one of the job's hosts.
	Host string `json:"host"`
	// Phases lists the phases the binding holds in, both where empty.
	Phases []string `json:"phases,omitempty"`
}

// JobHost is a host a job may reach, on its ports.
type JobHost struct {
	Name  string `json:"name"`
	Ports []int  `json:"ports"`
}

// JobReason is the reason a job's hosts stand in its allowlists.
const JobReason = "job"

// HTTPSPort is the port the host fetches a job's providers on.
const HTTPSPort = 443

// Allowlist hands back the job's hosts on their ports as an allowlist that holds while the job runs, every other
// destination kept out.
func (j Job) Allowlist() *Config {
	c := &Config{}
	// List every host of the job, needed while it runs
	for _, h := range j.Hosts {
		c.Hosts = append(c.Hosts, Host{Name: h.Name, Ports: h.Ports, NeededBy: NeededBy{Run: []string{JobReason}}})
	}
	return c
}

// ProviderAllowlist hands back the hosts the host fetches the job's providers from, over HTTPS, as an allowlist that
// keeps every other destination out, the hosts of the job's containers among them.
func (j Job) ProviderAllowlist() *Config {
	c := &Config{}
	// List every provider host on the HTTPS port
	for _, name := range j.Providers {
		c.Hosts = append(c.Hosts, Host{Name: name, Ports: []int{HTTPSPort}, NeededBy: NeededBy{Run: []string{JobReason}}})
	}
	return c
}

// IsJobName reports whether a name reads as a job's, lowercase words joined by dashes.
func IsJobName(name string) bool {
	return jobName.MatchString(name)
}

// In reports whether a job's binding holds in a phase.
func (s JobSecret) In(phase string) bool {
	return len(s.Phases) == 0 || slices.Contains(s.Phases, phase)
}

// FindJob hands back the job under a name, and reports whether the settings hold it.
func (c *Config) FindJob(name string) (Job, bool) {
	i := slices.IndexFunc(c.Jobs, func(j Job) bool { return j.Name == name })
	// Report a job the settings lack
	if i < 0 {
		return Job{}, false
	}
	return c.Jobs[i], true
}

// SetJob adds a job, or replaces the one under its name, and reports whether it replaced one. A policy that breaks a
// rule of a job is turned away, the settings left as they were.
func (c *Config) SetJob(j Job) (bool, error) {
	j = spelledJob(j)
	// Turn away a policy that breaks a rule
	if err := validateJob(j); err != nil {
		return false, err
	}
	i := slices.IndexFunc(c.Jobs, func(old Job) bool { return old.Name == j.Name })
	// Replace the job under the same name
	if i >= 0 {
		c.Jobs[i] = j
		return true, nil
	}
	c.Jobs = append(c.Jobs, j)
	c.order()
	return false, nil
}

// RemoveJob takes the job under a name off.
func (c *Config) RemoveJob(name string) error {
	i := slices.IndexFunc(c.Jobs, func(j Job) bool { return j.Name == name })
	// Name a job the settings lack
	if i < 0 {
		return fmt.Errorf("%w %s", ErrUnknownJob, name)
	}
	c.Jobs = slices.Delete(c.Jobs, i, i+1)
	return nil
}

// ReadJob reads a job's policy as JSON, and turns away a field outside the policy.
func ReadJob(r io.Reader) (Job, error) {
	var j Job
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	// Hand back text that fails to read as a policy
	if err := dec.Decode(&j); err != nil {
		return Job{}, fmt.Errorf("read the job's policy: %w", err)
	}
	return j, nil
}

// spelledJob writes each of a job's bindings in the one spelling the allowlist keeps.
func spelledJob(j Job) Job {
	j.Secrets = slices.Clone(j.Secrets)
	// Spell every binding of the job
	for i, s := range j.Secrets {
		s.Binding = spelled([]Binding{s.Binding})[0]
		j.Secrets[i] = s
	}
	return j
}

// validateJob holds a job's policy to the rules of a job, naming the first it breaks.
func validateJob(j Job) error {
	// Require a name in lowercase words joined by dashes
	if !jobName.MatchString(j.Name) {
		return fmt.Errorf("%w job name %q, want lowercase words joined by dashes like apply-example", ErrInvalid, j.Name)
	}
	checks := []func(Job) error{validateRun, validateApproval, validateLimits, validateKeys, validateHosts, validateProviders, validateSecrets, validatePlain, validateReturns}
	// Hold the job to every group of rules in turn
	for _, check := range checks {
		// Name the first rule the job breaks, with the job it breaks it in
		if err := check(j); err != nil {
			return fmt.Errorf("job %s: %w", j.Name, err)
		}
	}
	return nil
}

// validateRun holds what a job runs to its rules: the project, the ref, the features, the steps of each phase, and the
// plan file.
func validateRun(j Job) error {
	r, err := project.Parse(j.Project)
	// Require a project named as host/owner/name, the one form its copy and origin go by
	if err != nil || r.Short() != j.Project {
		return fmt.Errorf("%w project %q, want host/owner/name like github.com/owner/name", ErrInvalid, j.Project)
	}
	// Require one of the refs a job runs from
	if !slices.Contains(froms, j.From) {
		return fmt.Errorf("%w from %q, want %s", ErrInvalid, j.From, strings.Join(froms, " or "))
	}
	// Keep a pull request's job to its plan
	if j.From == FromPullRequest && len(j.Apply) > 0 {
		return fmt.Errorf("%w apply on a pull request, which plans alone", ErrInvalid)
	}
	// Require each feature once, by a name
	if err := onceEach("feature", j.Features, func(f string) bool { return f != "" && !strings.ContainsAny(f, " \t\n") }); err != nil {
		return err
	}
	// Require plan steps
	if len(j.Plan) == 0 {
		return fmt.Errorf("%w plan without steps", ErrInvalid)
	}
	// Require every step to name a command
	for _, step := range append(slices.Clone(j.Plan), j.Apply...) {
		// Name the first step that names nothing
		if strings.TrimSpace(step) == "" {
			return fmt.Errorf("%w empty step", ErrInvalid)
		}
	}
	// Require the steps' folder inside the checkout, where the job names one
	if j.Dir != "" && !inCheckout(j.Dir) {
		return fmt.Errorf("%w dir %q, want a folder inside the checkout", ErrInvalid, j.Dir)
	}
	// Require the plan file inside the checkout
	if !inCheckout(j.PlanFile) {
		return fmt.Errorf("%w planFile %q, want a path inside the checkout", ErrInvalid, j.PlanFile)
	}
	return nil
}

// validateApproval requires a job to ask approval of what it shows, and of the plan where it applies one.
func validateApproval(j Job) error {
	// Require at least one thing to approve
	if len(j.Approve) == 0 {
		return fmt.Errorf("%w approve without %s", ErrInvalid, strings.Join(approvals, " or "))
	}
	// Require each approval once, of one the job shows
	if err := onceEach("approve", j.Approve, func(a string) bool { return slices.Contains(approvals, a) }); err != nil {
		return err
	}
	// Require the plan's approval where the job applies it
	if len(j.Apply) > 0 && !slices.Contains(j.Approve, ApprovePlan) {
		return fmt.Errorf("%w apply without approving the plan", ErrInvalid)
	}
	return nil
}

// validateLimits requires every limit of a job, each in its own form.
func validateLimits(j Job) error {
	l := j.Limits
	d, err := time.ParseDuration(l.Time)
	// Require a deadline above zero
	if err != nil || d <= 0 {
		return fmt.Errorf("%w limits.time %q, want a duration above zero like 10m", ErrInvalid, l.Time)
	}
	// Require a processor or more
	if l.CPUs < 1 {
		return fmt.Errorf("%w limits.cpus %d, want one or more", ErrInvalid, l.CPUs)
	}
	// Require memory in whole MiB or GiB
	if _, err := size.ParseMemory(l.Memory); err != nil {
		return fmt.Errorf("%w limits.memory %q, want whole MiB or GiB like 1GiB", ErrInvalid, l.Memory)
	}
	// Require a process or more
	if l.PIDs < 1 {
		return fmt.Errorf("%w limits.pids %d, want one or more", ErrInvalid, l.PIDs)
	}
	return nil
}

// validateKeys requires each key once by its name, decrypting files inside the checkout.
func validateKeys(j Job) error {
	var names []string
	// Check every key
	for _, k := range j.Keys {
		names = append(names, k.Name)
		// Require files to decrypt
		if len(k.Decrypts) == 0 {
			return fmt.Errorf("%w key %s decrypts nothing", ErrInvalid, k.Name)
		}
		// Require each file once, inside the checkout
		if err := onceEach("decrypts", k.Decrypts, inCheckout); err != nil {
			return err
		}
	}
	return onceEach("key", names, jobName.MatchString)
}

// validateHosts requires hosts the allowlist takes, each once with its ports.
func validateHosts(j Job) error {
	seen := map[string]bool{}
	// Check every host
	for _, h := range j.Hosts {
		// Require a host on the allowlist's terms
		if err := validate(Change{Name: h.Name, Ports: h.Ports}); err != nil {
			return err
		}
		// Require ports, and each host once in any spelling
		if len(h.Ports) == 0 || seen[spelling(h.Name)] {
			return fmt.Errorf("%w host %s lacks a port or is listed twice", ErrInvalid, h.Name)
		}
		seen[spelling(h.Name)] = true
	}
	return nil
}

// validateProviders requires each provider host once in any spelling, on the allowlist's terms over HTTPS.
func validateProviders(j Job) error {
	seen := map[string]bool{}
	// Check every provider host
	for _, name := range j.Providers {
		// Require a host on the allowlist's terms
		if err := validate(Change{Name: name, Ports: []int{HTTPSPort}}); err != nil {
			return fmt.Errorf("providers: %w", err)
		}
		// Require each host once in any spelling
		if seen[spelling(name)] {
			return fmt.Errorf("%w provider host %s listed twice", ErrInvalid, name)
		}
		seen[spelling(name)] = true
	}
	return nil
}

// validateSecrets requires each binding on a host and ports of the job, in its phases, once per secret, host and
// phase, without a helper or an end of its own.
func validateSecrets(j Job) error {
	bound := map[string]bool{}
	// Check every binding
	for _, s := range j.Secrets {
		// Hold the binding to the rules of a host's binding
		if err := validateBinding(s.Host, s.Binding); err != nil {
			return err
		}
		// Keep helpers and end times to the cage's bindings, as a job's binding ends with the job
		if len(s.Helper) > 0 || s.Expires != "" {
			return fmt.Errorf("%w secret %s with a helper or an end, which a job's binding goes without", ErrInvalid, s.Name)
		}
		i := slices.IndexFunc(j.Hosts, func(h JobHost) bool { return h.Name == s.Host })
		// Require the binding's host among the job's hosts
		if i < 0 {
			return fmt.Errorf("%w secret %s on %s, a host outside the job", ErrInvalid, s.Name, s.Host)
		}
		// Require the binding's ports among its host's
		for _, p := range s.Ports {
			// Name the first port the host leaves closed
			if !slices.Contains(j.Hosts[i].Ports, p) {
				return fmt.Errorf("%w secret %s on %s:%d, a port outside the host", ErrInvalid, s.Name, s.Host, p)
			}
		}
		// Require each phase once, of the job's phases
		if err := onceEach("phase", s.Phases, func(p string) bool { return slices.Contains(jobPhases, p) }); err != nil {
			return err
		}
		// Keep a pull request's bindings to its plan
		if j.From == FromPullRequest && slices.Contains(s.Phases, ApplyPhase) {
			return fmt.Errorf("%w secret %s in the apply on a pull request, which plans alone", ErrInvalid, s.Name)
		}
		// Bind each secret to a host once per phase
		for _, p := range jobPhases {
			key := s.Name + " " + spelling(s.Host) + " " + p
			// Name a secret bound twice in one phase
			if s.In(p) && bound[key] {
				return fmt.Errorf("%w secret %s bound to %s twice in the %s", ErrInvalid, s.Name, s.Host, p)
			}
			bound[key] = bound[key] || s.In(p)
		}
	}
	return nil
}

// validatePlain requires each plain value once, by an env name apart from every secret's, and keeps plain values off a
// pull request's job, whose head could write them into its log in any form.
func validatePlain(j Job) error {
	// Keep a pull request's job to markers alone
	if j.From == FromPullRequest && len(j.Plain) > 0 {
		return fmt.Errorf("%w plain values on a pull request, whose head could write them into its log", ErrInvalid)
	}
	// Require each value once, by an env name
	if err := onceEach("plain", j.Plain, envName.MatchString); err != nil {
		return err
	}
	// Keep the plain values apart from the secrets, which reach the job as markers alone
	for _, s := range j.Secrets {
		// Name a secret also named plain
		if slices.Contains(j.Plain, s.Name) {
			return fmt.Errorf("%w plain %s, a secret the proxy swaps in", ErrInvalid, s.Name)
		}
	}
	return nil
}

// validateReturns requires each return once, the log or a file inside the checkout, and keeps on the host the plan
// file, every file a key decrypts and every folder that holds one. A pull request's job hands back its log alone.
func validateReturns(j Job) error {
	// Require each return once, inside the checkout and outside git's own folder, which the cage's git runs from
	if err := onceEach("returns", j.Returns, func(r string) bool { return r == ReturnLog || inCheckout(r) && !inGit(r) }); err != nil {
		return err
	}
	// Keep a pull request's job to its log, as the files its head writes stay on the host
	if j.From == FromPullRequest && slices.ContainsFunc(j.Returns, func(r string) bool { return r != ReturnLog }) {
		return fmt.Errorf("%w returns a file on a pull request, which hands back its log alone", ErrInvalid)
	}
	kept := []string{j.PlanFile}
	// Keep every file a key decrypts on the host
	for _, k := range j.Keys {
		kept = append(kept, k.Decrypts...)
	}
	// Hold every file the job hands back apart from what stays on the host
	for _, r := range j.Returns {
		// Name a return that is, or holds, a file that stays on the host
		for _, p := range kept {
			// Turn away the file itself and every folder above it
			if r != ReturnLog && (p == r || strings.HasPrefix(p, r+"/")) {
				return fmt.Errorf("%w returns %s, which holds %s, a file that stays on the host", ErrInvalid, r, p)
			}
		}
	}
	return nil
}

// onceEach requires each entry of a list once, in a form the check takes, naming the first that breaks either.
func onceEach(field string, list []string, ok func(string) bool) error {
	seen := map[string]bool{}
	// Check every entry
	for _, v := range list {
		// Name an entry in another form, or listed twice
		if !ok(v) || seen[v] {
			return fmt.Errorf("%w %s %q is malformed or listed twice", ErrInvalid, field, v)
		}
		seen[v] = true
	}
	return nil
}

// inGit reports whether a path lies in a folder of git's own, by any case, as a case-blind file system sees it.
func inGit(p string) bool {
	return slices.ContainsFunc(strings.Split(p, "/"), func(part string) bool { return strings.EqualFold(part, ".git") })
}

// inCheckout reports whether a path names a file inside the checkout: relative, slash-separated and clean.
func inCheckout(p string) bool {
	return p != "." && fs.ValidPath(p)
}

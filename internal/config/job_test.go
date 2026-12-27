package config_test

import (
	"encoding/json"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// aJob hands a test a job that plans on main and applies the approved plan, reaching one host with a secret that
// reads in the plan and writes in the apply.
func aJob() config.Job {
	return config.Job{
		Name:     fixture.Job,
		Project:  fixture.Project,
		From:     config.FromMain,
		Approve:  []string{config.ApprovePolicy, config.ApprovePlan},
		Features: []string{fixture.Feature},
		Dir:      fixture.JobDir,
		Plan:     []string{fixture.InitStep, fixture.PlanStep},
		PlanFile: fixture.PlanFile,
		Apply:    []string{fixture.InitStep, fixture.ApplyStep},
		Limits:   config.JobLimits{Time: fixture.JobTime, CPUs: fixture.JobCPUs, Memory: fixture.JobMemory, PIDs: fixture.JobPIDs},
		Keys:     []config.JobKey{{Name: fixture.AgeKey, Decrypts: []string{fixture.SecretsFile}}},
		Secrets: []config.JobSecret{
			{Name: fixture.Secret, Inject: []string{fixture.HeaderSite}, Methods: []string{fixture.Method}, Host: fixture.Subdomain, Ports: []int{fixture.Port}, Phases: []string{config.PlanPhase}},
			{Name: fixture.Secret, Inject: []string{fixture.HeaderSite}, Host: fixture.Subdomain, Ports: []int{fixture.Port}, Phases: []string{config.ApplyPhase}},
		},
		Plain:     []string{fixture.PlainName},
		Hosts:     []config.JobHost{{Name: fixture.Subdomain, Ports: []int{fixture.Port}}},
		Providers: []string{fixture.Host},
		Returns:   []string{fixture.EncryptedState, config.ReturnLog},
	}
}

// aPullRequestJob hands a test a job that plans on a pull request alone and hands back its log alone.
func aPullRequestJob() config.Job {
	j := aJob()
	j.Name, j.From, j.Apply, j.Approve = fixture.OtherJob, config.FromPullRequest, nil, []string{config.ApprovePolicy}
	j.Secrets = j.Secrets[:1]
	j.Returns = []string{config.ReturnLog}
	j.Plain = nil
	return j
}

// A new job joins the home's settings as its policy names it.
func TestSetJobAddsTheJob(t *testing.T) {
	var c config.Config

	replaced, err := c.SetJob(aJob())

	// Stop when the job is turned away
	if err != nil {
		t.Fatalf("SetJob(%s) = %v", fixture.Job, err)
	}
	// Require the job as the policy names it
	if diff := cmp.Diff([]config.Job{aJob()}, c.Jobs); diff != "" || replaced {
		t.Errorf("SetJob(%s) replaced %v, jobs (-want +got):\n%s", fixture.Job, replaced, diff)
	}
}

// A job under a name the settings hold already replaces the one before it.
func TestSetJobReplacesTheJobOfTheSameName(t *testing.T) {
	c := config.Config{Jobs: []config.Job{aJob()}}
	next := aJob()
	next.Limits.Time = fixture.Duration

	replaced, err := c.SetJob(next)

	// Stop when the job is turned away
	if err != nil {
		t.Fatalf("SetJob(%s) = %v", fixture.Job, err)
	}
	// Require the new policy alone, reported as a replacement
	if diff := cmp.Diff([]config.Job{next}, c.Jobs); diff != "" || !replaced {
		t.Errorf("SetJob(%s) replaced %v, jobs (-want +got):\n%s", fixture.Job, replaced, diff)
	}
}

// A job that plans on a pull request and applies nothing joins the settings.
func TestSetJobTakesAPlanOnAPullRequest(t *testing.T) {
	var c config.Config

	_, err := c.SetJob(aPullRequestJob())

	// Require the job to join
	if err != nil {
		t.Errorf("SetJob(%s) = %v", fixture.OtherJob, err)
	}
}

// A job's bindings keep one spelling: methods in upper case and header names in their canonical form.
func TestSetJobSpellsItsBindings(t *testing.T) {
	var c config.Config
	j := aJob()
	j.Secrets[0].Methods = []string{strings.ToLower(fixture.Method)}
	j.Secrets[0].Inject = []string{"header:" + strings.ToLower(fixture.HeaderName)}

	_, err := c.SetJob(j)

	// Stop when the job is turned away
	if err != nil {
		t.Fatalf("SetJob(%s) = %v", fixture.Job, err)
	}
	// Require the binding in the one spelling
	if diff := cmp.Diff(aJob().Secrets, c.Jobs[0].Secrets); diff != "" {
		t.Errorf("secrets (-want +got):\n%s", diff)
	}
}

// brokenJobs are policies that each break one rule of a job, by what they break.
var brokenJobs = map[string]func(*config.Job){
	"empty name":                        func(j *config.Job) { j.Name = "" },
	"uppercase name":                    func(j *config.Job) { j.Name = strings.ToUpper(fixture.Job) },
	"unknown from":                      func(j *config.Job) { j.From = "develop" },
	"no project":                        func(j *config.Job) { j.Project = "" },
	"project without its host":          func(j *config.Job) { j.Project = fixture.Repo },
	"project as an address":             func(j *config.Job) { j.Project = fixture.ProjectOrigin },
	"project that climbs out":           func(j *config.Job) { j.Project = fixture.EscapingProject },
	"project with a clone's suffix":     func(j *config.Job) { j.Project = fixture.ClonedProject },
	"empty approve":                     func(j *config.Job) { j.Approve = nil },
	"unknown approve":                   func(j *config.Job) { j.Approve = []string{"everything"} },
	"apply without plan approval":       func(j *config.Job) { j.Approve = []string{config.ApprovePolicy} },
	"empty feature":                     func(j *config.Job) { j.Features = []string{""} },
	"feature twice":                     func(j *config.Job) { j.Features = []string{fixture.Feature, fixture.Feature} },
	"no plan steps":                     func(j *config.Job) { j.Plan = nil },
	"empty plan step":                   func(j *config.Job) { j.Plan = []string{""} },
	"empty apply step":                  func(j *config.Job) { j.Apply = []string{" "} },
	"no plan file":                      func(j *config.Job) { j.PlanFile = "" },
	"plan file from the root":           func(j *config.Job) { j.PlanFile = "/" + fixture.PlanFile },
	"plan file above the checkout":      func(j *config.Job) { j.PlanFile = "../" + fixture.PlanFile },
	"dir from the root":                 func(j *config.Job) { j.Dir = "/" + fixture.JobDir },
	"dir above the checkout":            func(j *config.Job) { j.Dir = "../" + fixture.JobDir },
	"dir with a closing slash":          func(j *config.Job) { j.Dir = fixture.JobDir + "/" },
	"dir as a dot":                      func(j *config.Job) { j.Dir = "." },
	"apply on a pull request":           func(j *config.Job) { j.From = config.FromPullRequest },
	"no time":                           func(j *config.Job) { j.Limits.Time = "" },
	"time of zero":                      func(j *config.Job) { j.Limits.Time = "0s" },
	"time in words":                     func(j *config.Job) { j.Limits.Time = "soon" },
	"no processors":                     func(j *config.Job) { j.Limits.CPUs = 0 },
	"memory in docker's form":           func(j *config.Job) { j.Limits.Memory = "1g" },
	"no memory":                         func(j *config.Job) { j.Limits.Memory = "" },
	"no processes":                      func(j *config.Job) { j.Limits.PIDs = 0 },
	"key without a name":                func(j *config.Job) { j.Keys[0].Name = "" },
	"key named in upper case":           func(j *config.Job) { j.Keys[0].Name = strings.ToUpper(fixture.AgeKey) },
	"key that decrypts nothing":         func(j *config.Job) { j.Keys[0].Decrypts = nil },
	"key that decrypts from the root":   func(j *config.Job) { j.Keys[0].Decrypts = []string{"/" + fixture.SecretsFile} },
	"key twice":                         func(j *config.Job) { j.Keys = append(j.Keys, j.Keys[0]) },
	"secret on a host outside the job":  func(j *config.Job) { j.Secrets[0].Host = fixture.OtherHost },
	"secret on a port outside the host": func(j *config.Job) { j.Secrets[0].Ports = []int{fixture.OtherPort} },
	"secret with a helper":              func(j *config.Job) { j.Secrets[0].Helper = []string{fixture.Helper} },
	"secret with an end":                func(j *config.Job) { j.Secrets[0].Expires = fixture.InAnHourText },
	"secret in an unknown phase":        func(j *config.Job) { j.Secrets[0].Phases = []string{"deploy"} },
	"secret bound twice in a phase":     func(j *config.Job) { j.Secrets[1].Phases = nil },
	"secret with an unknown site":       func(j *config.Job) { j.Secrets[0].Inject = []string{"cookie"} },
	"secret in lower case":              func(j *config.Job) { j.Secrets[0].Name = strings.ToLower(fixture.Secret) },
	"plain value in lower case":         func(j *config.Job) { j.Plain = []string{strings.ToLower(fixture.PlainName)} },
	"plain value twice":                 func(j *config.Job) { j.Plain = []string{fixture.PlainName, fixture.PlainName} },
	"plain value that is a secret":      func(j *config.Job) { j.Plain = []string{fixture.Secret} },
	"host with a broken name": func(j *config.Job) {
		j.Hosts = append(j.Hosts, config.JobHost{Name: "bad host!", Ports: []int{fixture.Port}})
	},
	"host without ports": func(j *config.Job) { j.Hosts = append(j.Hosts, config.JobHost{Name: fixture.Host}) },
	"host on loopback": func(j *config.Job) {
		j.Hosts = append(j.Hosts, config.JobHost{Name: fixture.LoopbackAddress, Ports: []int{fixture.Port}})
	},
	"host twice":                       func(j *config.Job) { j.Hosts = append(j.Hosts, j.Hosts[0]) },
	"provider host with a broken name": func(j *config.Job) { j.Providers = []string{"bad host!"} },
	"provider host on loopback":        func(j *config.Job) { j.Providers = []string{fixture.LoopbackAddress} },
	"provider host twice":              func(j *config.Job) { j.Providers = []string{fixture.Host, fixture.Host} },
	"return from the root":             func(j *config.Job) { j.Returns = []string{"/" + fixture.EncryptedState} },
	"return of the plan file":          func(j *config.Job) { j.Returns = []string{fixture.PlanFile} },
	"return of a decrypted file":       func(j *config.Job) { j.Returns = []string{fixture.SecretsFile} },
	"return of the plan file's folder": func(j *config.Job) { j.Returns = []string{path.Dir(fixture.PlanFile)} },
	"return of a decrypted file's folder": func(j *config.Job) {
		j.Returns = []string{path.Dir(fixture.SecretsFile)}
	},
	"return twice":             func(j *config.Job) { j.Returns = []string{fixture.EncryptedState, fixture.EncryptedState} },
	"return into git's folder": func(j *config.Job) { j.Returns = []string{path.Join(".git", "hooks", fixture.Job)} },
	"return into a nested git's folder": func(j *config.Job) {
		j.Returns = []string{path.Join(fixture.JobDir, ".GIT", "config")}
	},
}

// A policy that breaks a rule of a job is turned away, the settings left as they were.
func TestSetJobTurnsAwayABrokenPolicy(t *testing.T) {
	// Hand every broken policy to the settings
	for name, breaks := range brokenJobs {
		t.Run(name, func(t *testing.T) {
			var c config.Config
			j := aJob()
			breaks(&j)

			_, err := c.SetJob(j)

			// Require the policy turned away as invalid, with no job added
			if !errors.Is(err, config.ErrInvalid) || len(c.Jobs) != 0 {
				t.Errorf("SetJob(%s) = %v with %d jobs, want ErrInvalid and none", name, err, len(c.Jobs))
			}
		})
	}
}

// A pull-request job binds its secrets for the plan alone, the one phase it runs.
func TestSetJobTurnsAwayAnApplyBindingOnAPullRequest(t *testing.T) {
	var c config.Config
	j := aPullRequestJob()
	j.Secrets[0].Phases = []string{config.ApplyPhase}

	_, err := c.SetJob(j)

	// Require the binding turned away
	if !errors.Is(err, config.ErrInvalid) {
		t.Errorf("SetJob(%s) = %v, want ErrInvalid", fixture.OtherJob, err)
	}
}

// A pull-request job hands back its log alone, as a file it writes could carry what the head of a pull request put
// there.
func TestSetJobTurnsAwayAFileReturnOnAPullRequest(t *testing.T) {
	var c config.Config
	j := aPullRequestJob()
	j.Returns = []string{fixture.EncryptedState, config.ReturnLog}

	_, err := c.SetJob(j)

	// Require the return turned away with its reason
	if !errors.Is(err, config.ErrInvalid) || !strings.Contains(err.Error(), "pull request") {
		t.Errorf("SetJob(%s) = %v, want ErrInvalid naming the pull request", fixture.OtherJob, err)
	}
}

// A pull-request job takes no plain value, as the head of a pull request could write it into the log in any form.
func TestSetJobTurnsAwayAPlainValueOnAPullRequest(t *testing.T) {
	var c config.Config
	j := aPullRequestJob()
	j.Plain = []string{fixture.PlainName}

	_, err := c.SetJob(j)

	// Require the plain value turned away with its reason
	if !errors.Is(err, config.ErrInvalid) || !strings.Contains(err.Error(), "pull request") {
		t.Errorf("SetJob(%s) = %v, want ErrInvalid naming the pull request", fixture.OtherJob, err)
	}
}

// Removing a job takes it off and keeps every other.
func TestRemoveJobTakesTheJobOff(t *testing.T) {
	c := config.Config{Jobs: []config.Job{aJob(), aPullRequestJob()}}

	err := c.RemoveJob(fixture.Job)

	// Stop when the removal is turned away
	if err != nil {
		t.Fatalf("RemoveJob(%s) = %v", fixture.Job, err)
	}
	// Require the other job alone
	if diff := cmp.Diff([]config.Job{aPullRequestJob()}, c.Jobs); diff != "" {
		t.Errorf("jobs (-want +got):\n%s", diff)
	}
}

// Removing a job the settings lack names it as unknown.
func TestRemoveJobTurnsAwayAnUnknownJob(t *testing.T) {
	var c config.Config

	err := c.RemoveJob(fixture.Job)

	// Require the job named as unknown
	if !errors.Is(err, config.ErrUnknownJob) {
		t.Errorf("RemoveJob(%s) = %v, want ErrUnknownJob", fixture.Job, err)
	}
}

// A job's policy reads from JSON, and a field outside the policy is turned away.
func TestReadJobTurnsAwayAnUnknownField(t *testing.T) {
	_, err := config.ReadJob(strings.NewReader(`{"plan": [], "image": "ubuntu"}`))

	// Require the unknown field named
	if err == nil || !strings.Contains(err.Error(), "image") {
		t.Errorf("ReadJob = %v, want the field image named", err)
	}
}

// A job's policy reads from JSON as the settings write it.
func TestReadJobReadsWhatSaveWrites(t *testing.T) {
	home := t.TempDir()
	c := config.Config{Jobs: []config.Job{aJob()}}
	// Stop when the settings stay unwritten
	if err := c.Save(home); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	loaded, err := config.Load(home)
	// Stop when the settings fail to load
	if err != nil {
		t.Fatalf("Setup: Load = %v", err)
	}
	want, ok := loaded.FindJob(fixture.Job)
	// Stop when the job went missing
	if !ok {
		t.Fatalf("Setup: FindJob(%s) found nothing", fixture.Job)
	}

	got, err := config.ReadJob(strings.NewReader(jobJSON(t, want)))

	// Require the same policy back
	if diff := cmp.Diff(want, got); err != nil || diff != "" {
		t.Errorf("ReadJob = %v, (-want +got):\n%s", err, diff)
	}
}

// A settings file that holds a broken job, or a job twice, fails to load.
func TestLoadTurnsAwayABrokenJob(t *testing.T) {
	broken := aJob()
	broken.Limits.PIDs = 0
	files := map[string][]config.Job{"broken job": {broken}, "job twice": {aJob(), aJob()}}
	// Load every file in its own home
	for name, jobs := range files {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			data := `{"stores": [], "hosts": [], "jobs": [` + strings.Join(jobsJSON(t, jobs), ",") + `]}`
			// Stop when the file stays unwritten
			if err := os.WriteFile(filepath.Join(home, config.File), []byte(data), 0o600); err != nil {
				t.Fatalf("Setup: %v", err)
			}

			_, err := config.Load(home)

			// Require the file turned away as malformed
			if !errors.Is(err, config.ErrMalformed) {
				t.Errorf("Load = %v, want ErrMalformed", err)
			}
		})
	}
}

// jobJSON writes a job's policy as JSON.
func jobJSON(t *testing.T, j config.Job) string {
	t.Helper()
	data, err := json.Marshal(j)
	// Stop when the policy fails to encode
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return string(data)
}

// jobsJSON writes each job's policy as JSON.
func jobsJSON(t *testing.T, jobs []config.Job) []string {
	t.Helper()
	out := make([]string, len(jobs))
	// Write every policy
	for i, j := range jobs {
		out[i] = jobJSON(t, j)
	}
	return out
}

// A job's allowlist lets through its own hosts on their ports while it runs, and keeps every other destination out.
func TestAJobsAllowlistHoldsItsOwnHostsAlone(t *testing.T) {
	allow := aJob().Allowlist()
	dests := map[string]struct {
		host string
		port int
		want bool
	}{
		"its host on its port":   {fixture.Subdomain, fixture.Port, true},
		"its host on a port":     {fixture.Subdomain, fixture.OtherPort, false},
		"a host outside the job": {fixture.OtherHost, fixture.Port, false},
	}
	// Ask the allowlist of each destination
	for name, d := range dests {
		t.Run(name, func(t *testing.T) {
			_, got := allow.Rule(config.Run, "tcp", d.host, d.port)

			// Require the job's hosts alone
			if got != d.want {
				t.Errorf("Rule(%s:%d) = %v, want %v", d.host, d.port, got, d.want)
			}
		})
	}
}

// A job's provider allowlist lets the host fetch from its provider hosts over HTTPS alone, apart from the hosts its
// containers reach.
func TestAJobsProviderAllowlistHoldsItsProviderHostsAlone(t *testing.T) {
	allow := aJob().ProviderAllowlist()
	dests := map[string]struct {
		host string
		port int
		want bool
	}{
		"its provider host over HTTPS": {fixture.Host, config.HTTPSPort, true},
		"its provider host on a port":  {fixture.Host, fixture.OtherPort, false},
		"a host its containers reach":  {fixture.Subdomain, fixture.Port, false},
		"a host outside the job":       {fixture.OtherHost, config.HTTPSPort, false},
	}
	// Ask the allowlist of each destination
	for name, d := range dests {
		t.Run(name, func(t *testing.T) {
			_, got := allow.Rule(config.Run, "tcp", d.host, d.port)

			// Require the job's provider hosts alone
			if got != d.want {
				t.Errorf("Rule(%s:%d) = %v, want %v", d.host, d.port, got, d.want)
			}
		})
	}
}

// A job that names no provider host lets the host fetch no provider.
func TestAJobWithoutProviderHostsFetchesNone(t *testing.T) {
	j := aJob()
	j.Providers = nil

	_, got := j.ProviderAllowlist().Rule(config.Run, "tcp", fixture.Host, config.HTTPSPort)

	// Require every host kept out
	if got {
		t.Errorf("Rule(%s) = true, want every host kept out", fixture.Host)
	}
}

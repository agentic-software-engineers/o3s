package suites_test

import (
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"go.yaml.in/yaml/v3"
)

// repo is the repository the scripts under test run for.
const repo = "example/project"

// step is one step of a job or of an action, with the script it runs.
type step struct {
	ID   string `yaml:"id"`
	Name string `yaml:"name"`
	Run  string `yaml:"run"`
}

// script is one step's script with the fake commands and the variables it runs with.
type script struct {
	run string
	env map[string]string
	dir string
}

// aScript hands back the script of the one step pick names in the file, a workflow or an action, with each fake
// command's shell body on its path.
func aScript(t *testing.T, file string, fakes map[string]string, pick func(job string, s step) bool) script {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, file))
	// Stop when the file stays unread
	if err != nil {
		t.Fatalf("Setup: read %s = %v", file, err)
	}
	var doc struct {
		Jobs map[string]struct {
			Steps []step `yaml:"steps"`
		} `yaml:"jobs"`
		Runs struct {
			Steps []step `yaml:"steps"`
		} `yaml:"runs"`
	}
	// Stop when the file holds no YAML
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("Setup: decode %s = %v", file, err)
	}
	var runs []string
	// Take the picked step of an action
	for _, s := range doc.Runs.Steps {
		// Take the step picked
		if pick("", s) {
			runs = append(runs, s.Run)
		}
	}
	// Take the picked step of a workflow's jobs
	for job, held := range doc.Jobs {
		// Look at each step of the job
		for _, s := range held.Steps {
			// Take the step picked
			if pick(job, s) {
				runs = append(runs, s.Run)
			}
		}
	}
	// Stop when the file holds the step never or more than once
	if len(runs) != 1 {
		t.Fatalf("Setup: %s holds the step %d times, want once", file, len(runs))
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	// Stop when the fake commands have no place
	if err := os.Mkdir(bin, 0o750); err != nil {
		t.Fatalf("Setup: make %s = %v", bin, err)
	}
	// Put each fake command on the path
	for name, body := range fakes {
		// Stop when the fake command stays unwritten
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatalf("Setup: write the fake %s = %v", name, err)
		}
	}
	return script{run: runs[0], dir: dir, env: map[string]string{
		"GITHUB_OUTPUT":     filepath.Join(dir, "output"),
		"GITHUB_REPOSITORY": repo,
		"GITHUB_SERVER_URL": "https://github.com",
		"PATH":              bin + string(os.PathListSeparator) + os.Getenv("PATH"),
		"RUNNER_TEMP":       dir,
	}}
}

// start runs the script with the further variables and hands back what it printed, what it wrote to the step's output,
// and whether it passed.
func (s script) start(t *testing.T, env map[string]string) (printed, output string, passed bool) {
	t.Helper()
	bash, err := exec.LookPath("bash")
	// Leave a host without bash out, which no workflow job runs these scripts on
	if err != nil {
		t.Skip("bash is missing")
	}
	cmd := exec.CommandContext(t.Context(), bash, "--noprofile", "--norc", "-eo", "pipefail", "-c", s.run)
	cmd.Dir = root
	cmd.Env = os.Environ()
	// Set the script's own variables first and the caller's over them
	for _, vars := range []map[string]string{s.env, env} {
		// Set each variable in a stable order
		for _, name := range slices.Sorted(maps.Keys(vars)) {
			cmd.Env = append(cmd.Env, name+"="+vars[name])
		}
	}
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	// Stop when the script never ran
	if err != nil && !errors.As(err, &exit) {
		t.Fatalf("Setup: run the script = %v", err)
	}
	written, readErr := os.ReadFile(s.env["GITHUB_OUTPUT"])
	// Stop when the output stays unread, apart from a script that writes none
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		t.Fatalf("Setup: read the step's output = %v", readErr)
	}
	return string(out), string(written), err == nil
}

// calls hands back the commands the fakes logged.
func (s script) calls(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(s.dir, "calls"))
	// Stop when the log stays unread, apart from a script that called nothing
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Setup: read the calls = %v", err)
	}
	return string(data)
}

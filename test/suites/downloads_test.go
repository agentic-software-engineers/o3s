package suites_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// vscodeServerAction is the action that downloads VS Code's server for the VM suite.
const vscodeServerAction = ".github/actions/vscode-server"

// The suites leave every download to their jobs' steps, so a test reaches its own servers alone and a failing download
// host fails no test.
func TestTheSuitesLeaveDownloadsToTheirJobs(t *testing.T) {
	var direct []string
	tests := os.DirFS(filepath.Join(root, "test"))

	err := fs.WalkDir(tests, ".", func(path string, d fs.DirEntry, err error) error {
		// Pass over folders, files other than tests, and this one, which names the client
		if err != nil || d.IsDir() || !strings.HasSuffix(path, "_test.go") || d.Name() == "downloads_test.go" {
			return err
		}
		data, err := fs.ReadFile(tests, path)
		// Note a test that reaches out through the client every host answers
		if strings.Contains(string(data), "http.DefaultClient") || strings.Contains(string(data), "http.Get(") {
			direct = append(direct, path)
		}
		return err
	})

	// Require every test read, and none that downloads
	if err != nil || len(direct) > 0 {
		t.Errorf("tests that download = %v, %v, want each download in a step of the job", direct, err)
	}
}

// Every job that runs the VM suite downloads VS Code's server first and names it to the suite, so the suite's checks of
// the server run there.
func TestEveryJobOfTheVMSuiteBringsVSCodesServer(t *testing.T) {
	data, err := os.ReadFile(workflow)
	// Stop when the workflow stays unread
	if err != nil {
		t.Fatalf("Setup: read %s = %v", workflow, err)
	}
	var doc struct {
		Jobs map[string]struct {
			Steps []struct {
				Uses string            `yaml:"uses"`
				Run  string            `yaml:"run"`
				Env  map[string]string `yaml:"env"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	// Stop when the workflow holds no YAML
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("Setup: decode %s = %v", workflow, err)
	}

	suites := 0
	// Look at each job's steps in order
	for name, job := range doc.Jobs {
		brought := false
		// Follow the server from its download to the suite
		for _, s := range job.Steps {
			brought = brought || s.Uses == "$/"+vscodeServerAction
			// Pass over a step that runs something else
			if !strings.Contains(s.Run, "./test/e2e/vm/") {
				continue
			}
			suites++
			// Require the server downloaded and named
			if got, want := s.Env["O3S_VSCODE_SERVER"], "${{ runner.temp }}/vscode/vscode-server.tar.gz"; !brought || got != want {
				t.Errorf("job %s downloads the server before the suite = %t and names it %q, want true and %q", name, brought, got, want)
			}
		}
	}
	// Require a job that runs the suite
	if suites == 0 {
		t.Errorf("%s runs the VM suite in no job", workflow)
	}
}

// VS Code's server arrives at the pinned commit for the runner's architecture, and a transient failure of its host is
// retried.
func TestVSCodesServerArrivesAtItsPin(t *testing.T) {
	pin, err := os.ReadFile(filepath.Join(root, "test/e2e/vm/testdata/vscode/server.env"))
	_, commit, found := strings.Cut(string(pin), "VSCODE_COMMIT=")
	// Stop when the pin names no commit
	if err != nil || !found {
		t.Fatalf("Setup: server.env = %q, %v, want VSCODE_COMMIT", pin, err)
	}
	s := aScript(t, vscodeServerAction+"/action.yaml", map[string]string{"curl": `printf '%s\n' "$@"`}, func(string, step) bool { return true })

	printed, _, passed := s.start(t, map[string]string{"RUNNER_ARCH": "ARM64"})

	args := strings.Fields(printed)
	url := "https://update.code.visualstudio.com/commit:" + strings.TrimSpace(commit) + "/server-linux-arm64/stable"
	// Require the pinned server, asked for with retries
	if !passed || !slices.Contains(args, url) || !slices.Contains(args, "--retry") {
		t.Errorf("curl ran with %q, passed = %t, want %s with --retry", args, passed, url)
	}
}

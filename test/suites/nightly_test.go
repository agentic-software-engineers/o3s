package suites_test

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// contributed and released are a contributor's pull request and the release's, as the API names their branch and author.
const (
	contributed = "feat/example contributor"
	released    = "release-please--branches--main ase-release[bot]"
)

// aMergeGroup hands back the ready job's state script in a merge group whose entry is the given pull request and whose
// commits change the binary, with the variables the event sets.
func aMergeGroup(t *testing.T, opened string) (script, map[string]string) {
	t.Helper()
	s := aScript(t, ".github/workflows/test.yaml", map[string]string{
		"gh": `case "$*" in *"/pulls/7 "*) echo "` + opened + `" ;; *) echo "unexpected: $*" >&2; exit 1 ;; esac` + "\n",
	}, func(job string, s step) bool { return job == "ready" && s.ID == "state" })
	origin := filepath.Join(s.dir, "srv", filepath.FromSlash(repo))
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", append([]string{
			"-C", origin, "-c", "user.name=" + fixture.CommitName, "-c", "user.email=" + fixture.CommitEmail, "-c", "commit.gpgsign=false",
		}, args...)...)
		out, err := cmd.CombinedOutput()
		// Stop when git fails
		if err != nil {
			t.Fatalf("Setup: git %v = %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	// Stop when the origin has no place
	if err := os.MkdirAll(filepath.Join(origin, "cmd"), 0o750); err != nil {
		t.Fatalf("Setup: make %s = %v", origin, err)
	}
	git("init", "-q")
	git("commit", "-q", "--allow-empty", "-m", "base")
	base := git("rev-parse", "HEAD")
	// Stop when the change stays unwritten
	if err := os.WriteFile(filepath.Join(origin, "cmd", "main.go"), []byte("package main\n"), 0o600); err != nil {
		t.Fatalf("Setup: write the change = %v", err)
	}
	git("add", "cmd/main.go")
	git("commit", "-q", "-m", "change")
	return s, map[string]string{
		"ASIDE":              "docs/content/*",
		"ASIDE_PULL_REQUEST": "internal/tui/*",
		"AUTHOR":             "",
		"GITHUB_EVENT_NAME":  "merge_group",
		"GITHUB_HEAD_REF":    "",
		"GITHUB_SERVER_URL":  "file://" + filepath.Join(s.dir, "srv"),
		"GROUP_BASE":         base,
		"GROUP_HEAD":         git("rev-parse", "HEAD"),
		"GROUP_REF":          "refs/heads/gh-readonly-queue/main/pr-7-" + base,
		"PULL_REQUEST":       "",
		"RELEASE_APP":        "ase-release[bot]",
		"RELEASE_BRANCH":     "release-please--branches--",
	}
}

// A merge group runs the few CLI setups a pull request runs, which hold every value of the model once.
func TestTheQueueRunsTheFewSetups(t *testing.T) {
	s, env := aMergeGroup(t, contributed)

	printed, output, passed := s.start(t, env)

	// Require the few setups and no release
	if !passed || !strings.Contains(output, "cli=setups-pr.tsv\n") || !strings.Contains(output, "releasing=false\n") {
		t.Errorf("state = %t\n%s%s, want cli=setups-pr.tsv and releasing=false", passed, output, printed)
	}
}

// A merge group leaves macOS out, whose jobs hold no entry and run again on main, so its runners serve the runs that wait
// for them.
func TestTheQueueLeavesMacOSOut(t *testing.T) {
	s, env := aMergeGroup(t, contributed)

	printed, output, passed := s.start(t, env)

	// Require no macOS job
	if !passed || !strings.Contains(output, "mac=false\n") {
		t.Errorf("state = %t\n%s%s, want mac=false", passed, output, printed)
	}
}

// The release's entry in the merge queue runs every CLI setup, so each release ships what every setup passed.
func TestTheReleasesQueueEntryRunsEverySetup(t *testing.T) {
	s, env := aMergeGroup(t, released)

	printed, output, passed := s.start(t, env)

	// Require every setup and the entry named as the release's
	if !passed || !strings.Contains(output, "cli=setups.golden\n") || !strings.Contains(output, "releasing=true\n") {
		t.Errorf("state = %t\n%s%s, want cli=setups.golden and releasing=true", passed, output, printed)
	}
}

// theGate hands back the step that holds a release to the nightly run, where the API lists the given nightly runs and
// runs started by hand.
func theGate(t *testing.T, nightly, byHand string) script {
	t.Helper()
	return aScript(t, ".github/workflows/test.yaml", map[string]string{
		"gh": `case "$*" in *event=schedule*) ` + nightly + ` ;; *event=workflow_dispatch*) ` + byHand + ` ;; *) exit 1 ;; esac` + "\n",
	}, func(job string, s step) bool { return job == "ready" && s.Name == "Require a green nightly run" })
}

// A release stays out of main while the latest nightly run is red, and names that run.
func TestARedNightlyHoldsTheRelease(t *testing.T) {
	s := theGate(t, `printf '9 failure https://example.com/9\n8 success https://example.com/8\n'`, `echo "7 success https://example.com/7"`)

	printed, _, passed := s.start(t, nil)

	// Require the gate shut with the red run named
	if passed || !strings.Contains(printed, "https://example.com/9") {
		t.Errorf("gate = %t\n%s, want it shut and naming run 9", passed, printed)
	}
}

// A green full run started by hand after a red nightly run lets the release through.
func TestANewerGreenRunByHandFreesTheRelease(t *testing.T) {
	s := theGate(t, `echo "9 failure https://example.com/9"`, `echo "10 success https://example.com/10"`)

	printed, _, passed := s.start(t, nil)

	// Require the gate open
	if !passed {
		t.Errorf("gate = false\n%s, want it open", printed)
	}
}

// A release stays out of main where the nightly runs stay unread, even though a run by hand is green.
func TestAnUnreadNightlyHoldsTheRelease(t *testing.T) {
	s := theGate(t, `exit 1`, `echo "7 success https://example.com/7"`)

	printed, _, passed := s.start(t, nil)

	// Require the gate shut
	if passed {
		t.Errorf("gate = true\n%s, want it shut", printed)
	}
}

// The nightly report waits for every other job of its workflow, so a red job never goes unreported.
func TestTheNightlyReportCoversEveryJob(t *testing.T) {
	// Look at each workflow that runs nightly
	for _, name := range []string{"test.yaml", "vm-image-nightly.yaml", "vm-image.yaml"} {
		data, err := os.ReadFile(filepath.Join(root, ".github", "workflows", name))
		// Stop when the workflow stays unread
		if err != nil {
			t.Fatalf("Setup: read %s = %v", name, err)
		}
		var doc struct {
			Jobs map[string]struct {
				Needs any `yaml:"needs"`
			} `yaml:"jobs"`
		}
		// Stop when the workflow holds no YAML
		if err := yaml.Unmarshal(data, &doc); err != nil {
			t.Fatalf("Setup: decode %s = %v", name, err)
		}
		needs, _ := doc.Jobs["nightly"].Needs.([]any)

		var missing []string
		// Name each job the report leaves out
		for _, job := range slices.Sorted(maps.Keys(doc.Jobs)) {
			// Leave the report itself out
			if job != "nightly" && !slices.Contains(needs, any(job)) {
				missing = append(missing, job)
			}
		}

		// Require every job covered
		if len(missing) > 0 {
			t.Errorf("%s nightly needs leave out %v, want every other job", name, missing)
		}
	}
}

// failed is a job of a nightly run that failed, and unserved and stopped are jobs that never finished, the first for
// want of a runner and the second stopped by a person, as the script reads them from the API.
const (
	failed   = `printf '1\tfailure\t- [cli (example)](https://example.com/job/1)\n'`
	unserved = `printf '2\tcancelled\t- [sign (example)](https://example.com/job/2)\n'` //nolint:misspell // the API spells it so
	stopped  = `printf '3\tcancelled\t- [lint (example)](https://example.com/job/3)\n'` //nolint:misspell // the API spells it so
)

// theReport hands back the script that words a nightly run's report, where the API lists the jobs the shell commands
// print as those that did not pass, with the variables its workflow sets.
func theReport(t *testing.T, red string, jobs ...string) (script, map[string]string) {
	t.Helper()
	s := aScript(t, ".github/workflows/nightly.yaml", map[string]string{"gh": `case "$*" in
*/attempts/*) ` + strings.Join(append(jobs, ":"), "; ") + ` ;;
*/check-runs/2/annotations*) echo "The job was not acquired by Runner of type hosted even after multiple attempts" ;;
*/check-runs/3/annotations*) echo "The run was canceled by @example." ;;
*/actions/runs/12*) echo 34 ;;
*event=schedule*) echo "8 aaaa" ;;
*event=workflow_dispatch*) echo "9 bbbb" ;;
*/compare/bbbb...cccc*) echo '- cccc ` + "`fix: change`" + `' ;;
*) echo "unexpected: $*" >&2; exit 1 ;;
esac
`}, func(_ string, s step) bool { return s.ID == "report" })
	return s, map[string]string{
		"GITHUB_RUN_ATTEMPT": "1",
		"GITHUB_RUN_ID":      "12",
		"GITHUB_RUN_NUMBER":  "12",
		"GITHUB_SHA":         "cccc",
		"GITHUB_WORKFLOW":    "check",
		"RED":                red,
		"RUN":                "https://example.com/run/12",
	}
}

// A red nightly run's report names the jobs that failed and the commits since the last green full run.
func TestARedNightlyNamesItsJobsAndCommits(t *testing.T) {
	s, env := theReport(t, "true", failed, unserved)

	printed, output, passed := s.start(t, env)

	// Require the run, the job and the commit named
	for _, want := range []string{"title=The nightly run of check is red\n", "https://example.com/run/12", "cli (example)", "- cccc `fix: change`"} {
		// Name what the report leaves out
		if !passed || !strings.Contains(output, want) {
			t.Errorf("report = %t\n%s%s, want %q", passed, output, printed, want)
		}
	}
}

// A nightly run's report tells a job that got no runner from one that a person stopped.
func TestARedNightlyNamesAJobWithoutARunner(t *testing.T) {
	s, env := theReport(t, "true", unserved, stopped)

	printed, output, passed := s.start(t, env)

	// Require the missing runner named on its own job alone
	if !passed || !strings.Contains(output, "job/2) got no runner\n") || !strings.Contains(output, "job/3)\n") {
		t.Errorf("report = %t\n%s%s, want job 2 alone without a runner", passed, output, printed)
	}
}

// A nightly run whose every red job got no runner asks for the jobs to run again and blames no commit.
func TestANightlyWithoutRunnersBlamesNoCommit(t *testing.T) {
	s, env := theReport(t, "true", unserved)

	printed, output, passed := s.start(t, env)

	// Require the way past named and no commit blamed
	if !passed || !strings.Contains(output, "Run the failed jobs again") || strings.Contains(output, "Revert") {
		t.Errorf("report = %t\n%s%s, want the jobs run again and no revert", passed, output, printed)
	}
}

// A green nightly run's report carries the title of the red one, so it finds the issue it resolves.
func TestAGreenNightlySharesTheRedOnesTitle(t *testing.T) {
	s, env := theReport(t, "false")

	printed, output, passed := s.start(t, env)

	// Require the shared title
	if !passed || !strings.Contains(output, "title=The nightly run of check is red\n") {
		t.Errorf("report = %t\n%s%s, want the red run's title", passed, output, printed)
	}
}

// theIssues hands back the script that reports a case, in a repository whose open issues are the given JSON list.
func theIssues(t *testing.T, open string) (script, map[string]string) {
	t.Helper()
	// Leave a host without jq out, which GitHub's runners carry
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("jq is missing")
	}
	s := aScript(t, ".github/actions/report-issue/action.yaml", map[string]string{"gh": `case "$*" in
"issue list"*) echo '` + open + `' ;;
*) echo "$*" >> "$RUNNER_TEMP/calls" ;;
esac
`}, func(_ string, s step) bool { return s.Run != "" })
	return s, map[string]string{"BODY": "It passed.", "LABEL": "bug", "RESOLVED": "true", "TITLE": "A case"}
}

// A case that is resolved closes the open issue that stands for it, with the reason as its comment.
func TestAResolvedCaseClosesItsIssue(t *testing.T) {
	s, env := theIssues(t, `[{"number":5,"title":"A case"}]`)

	printed, _, passed := s.start(t, env)

	// Require the issue closed with the reason
	if calls := s.calls(t); !passed || calls != "issue close 5 --repo "+repo+" --comment It passed.\n" {
		t.Errorf("report-issue = %t, called %q\n%s, want issue 5 closed with the reason", passed, calls, printed)
	}
}

// A case that is resolved and has no open issue leaves the issues as they are.
func TestAResolvedCaseWithoutAnIssueOpensNone(t *testing.T) {
	s, env := theIssues(t, `[]`)

	printed, _, passed := s.start(t, env)

	// Require no issue touched
	if calls := s.calls(t); !passed || calls != "" {
		t.Errorf("report-issue = %t, called %q\n%s, want nothing called", passed, calls, printed)
	}
}

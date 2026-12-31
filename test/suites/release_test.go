package suites_test

import (
	"os"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// aPullRequest hands back the ready job's state script on a pull request of the given branch and author, whose draft
// state, labels and title the API names as given and which changes the changelog and the binary, with the variables the
// event sets.
func aPullRequest(t *testing.T, opened, state string) (script, map[string]string) {
	t.Helper()
	s := aScript(t, ".github/workflows/test.yaml", map[string]string{
		"gh": `case "$*" in *"/pulls/7/files"*) printf 'CHANGELOG.md\ncmd/main.go\n' ;; *"/pulls/7 "*) echo "` + state + `" ;; *) echo "unexpected: $*" >&2; exit 1 ;; esac` + "\n",
	}, func(job string, s step) bool { return job == "ready" && s.ID == "state" })
	branch, author, _ := strings.Cut(opened, " ")
	return s, map[string]string{
		"ASIDE":              "*.md",
		"ASIDE_PULL_REQUEST": "internal/tui/*",
		"AUTHOR":             author,
		"GITHUB_EVENT_NAME":  "pull_request",
		"GITHUB_HEAD_REF":    branch,
		"PULL_REQUEST":       "7",
		"RELEASE_APP":        "ase-release[bot]",
		"RELEASE_BRANCH":     "release-please--branches--",
	}
}

// A pull request holds every suite where it releases a stable version or its label asks for them all, and only once it
// is ready for review.
func TestAPullRequestHoldsEverySuite(t *testing.T) {
	const every, few, none = "cli=setups.golden process=true vm=true every=true", "cli=setups-pr.tsv process=false vm=false every=false", "cli= process=false vm=false every=false"
	for name, tt := range map[string]struct{ opened, state, want string }{
		"stable release":                      {released, "false ,, chore(repo): release 1.2.3", every},
		"release candidate":                   {released, "false ,, chore(repo): release 1.2.3-rc.1", few},
		"stable release still a draft":        {released, "true ,, chore(repo): release 1.2.3", none},
		"contributor under a release's title": {contributed, "false ,, chore(repo): release 1.2.3", few},
		"contributor":                         {contributed, "false ,, feat(cli): add a command", few},
		"contributor asking for every suite":  {contributed, "false ,verify:all, feat(cli): add a command", every},
	} {
		t.Run(name, func(t *testing.T) {
			s, env := aPullRequest(t, tt.opened, tt.state)

			printed, output, passed := s.start(t, env)

			// Require each output wanted
			for _, want := range strings.FieldsSeq(tt.want) {
				// Name an output that differs
				if !passed || !strings.Contains("\n"+output, "\n"+want+"\n") {
					t.Errorf("state = %t\n%s%s, want %s", passed, output, printed, want)
				}
			}
		})
	}
}

// The required check asks the ready job whether the run holds every suite, so what runs and what a release waits for
// never differ.
func TestTheRequiredCheckReadsWhatTheReadyJobDecided(t *testing.T) {
	data, err := os.ReadFile(workflow)
	// Stop when the workflow stays unread
	if err != nil {
		t.Fatalf("Setup: read %s = %v", workflow, err)
	}
	var doc struct {
		Jobs map[string]struct {
			Steps []struct {
				With map[string]string `yaml:"with"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	// Stop when the workflow holds no YAML
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("Setup: decode %s = %v", workflow, err)
	}
	var skips string
	// Take the skips the required check allows
	for _, s := range doc.Jobs["merge-checks"].Steps {
		skips += s.With["allowed-skips"]
	}

	// Require the ready job's word alone, and nothing read from the event again
	if !strings.Contains(skips, "needs.ready.outputs.every != 'true'") || strings.Contains(skips, "github.") {
		t.Errorf("%s merge-checks allows the skips %q, want them to follow the ready job's every output alone", workflow, skips)
	}
}

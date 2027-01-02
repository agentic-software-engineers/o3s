package suites_test

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// aPullRequest hands back the ready job's state script on a pull request of the given branch and author, whose draft
// state and labels the API names as given and which changes the given file beside the changelog, with the variables the
// event sets.
func aPullRequest(t *testing.T, opened, state, file string) (script, map[string]string) {
	t.Helper()
	s := aScript(t, ".github/workflows/test.yaml", map[string]string{
		"gh": `case "$*" in *"/pulls/7/files"*) printf 'CHANGELOG.md\n` + file + `\n' ;; *"/pulls/7 "*) echo "` + state + `" ;; *) echo "unexpected: $*" >&2; exit 1 ;; esac` + "\n",
	}, func(job string, s step) bool { return job == "ready" && s.ID == "state" })
	branch, author, _ := strings.Cut(opened, " ")
	return s, map[string]string{
		"ASIDE":             "*.md",
		"AUTHOR":            author,
		"GITHUB_EVENT_NAME": "pull_request",
		"GITHUB_HEAD_REF":   branch,
		"MACOS_DRIVER":      "*_darwin.go",
		"PULL_REQUEST":      "7",
		"RELEASE_APP":       "ase-release[bot]",
		"RELEASE_BRANCH":    "release-please--branches--",
	}
}

// A pull request holds every suite where it releases a version or its label asks for them all, and only once it
// is ready for review.
func TestAPullRequestHoldsEverySuite(t *testing.T) {
	const every, few, none = "cli=setups.golden process=true vm=true every=true", "cli=setups-pr.tsv process=false vm=false every=false", "cli= process=false vm=false every=false"
	for name, tt := range map[string]struct{ opened, state, want string }{
		"release":                            {released, "false ,,", every},
		"release still a draft":              {released, "true ,,", none},
		"contributor":                        {contributed, "false ,,", few},
		"contributor asking for every suite": {contributed, "false ,verify:all,", every},
	} {
		t.Run(name, func(t *testing.T) {
			s, env := aPullRequest(t, tt.opened, tt.state, "cmd/main.go")

			printed, output, passed := s.start(t, env)

			// Require each output wanted
			for want := range strings.FieldsSeq(tt.want) {
				// Name an output that differs
				if !passed || !strings.Contains("\n"+output, "\n"+want+"\n") {
					t.Errorf("state = %t\n%s%s, want %s", passed, output, printed, want)
				}
			}
		})
	}
}

// The release's pull request lints and builds the release on macOS only once it is ready for review, so each change it
// collects as a draft leaves the few macOS runners free.
func TestADraftReleaseLeavesMacOSOut(t *testing.T) {
	for name, tt := range map[string]struct{ state, want string }{
		"draft": {"true ,,", "release=false\n"},
		"ready": {"false ,,", "release=true\n"},
	} {
		t.Run(name, func(t *testing.T) {
			s, env := aPullRequest(t, released, tt.state, "cmd/main.go")

			printed, output, passed := s.start(t, env)

			// Require the release jobs to follow the draft state
			if !passed || !strings.Contains("\n"+output, "\n"+tt.want) {
				t.Errorf("state = %t\n%s%s, want %q", passed, output, printed, tt.want)
			}
		})
	}
}

// Release-please opens the release's pull request as a draft, so it collects changes on the quick checks alone.
func TestTheReleaseCollectsChangesAsADraft(t *testing.T) {
	const config = root + "/.github/release-please/config.json"
	data, err := os.ReadFile(config)
	// Stop when the configuration stays unread
	if err != nil {
		t.Fatalf("Setup: read %s = %v", config, err)
	}
	var doc struct {
		Draft bool `json:"draft-pull-request"`
	}
	// Stop when the configuration holds no JSON
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("Setup: decode %s = %v", config, err)
	}

	// Require the pull request opened as a draft
	if !doc.Draft {
		t.Errorf("%s draft-pull-request = false, want true", config)
	}
}

// A draft's run always ends red at the required check, so a green run on the release's pull request held every suite,
// which is what a release reads from it.
func TestADraftsRunNeverEndsGreen(t *testing.T) {
	const hold = "Require a pull request ready for review"
	data, err := os.ReadFile(workflow)
	// Stop when the workflow stays unread
	if err != nil {
		t.Fatalf("Setup: read %s = %v", workflow, err)
	}
	var doc struct {
		Jobs map[string]struct {
			If    string `yaml:"if"`
			Steps []struct {
				Name string `yaml:"name"`
				If   string `yaml:"if"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	// Stop when the workflow holds no YAML
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("Setup: decode %s = %v", workflow, err)
	}
	check := doc.Jobs["merge-checks"]
	held := ""
	// Find the step that holds a draft
	for _, s := range check.Steps {
		// Take its condition
		if s.Name == hold {
			held = s.If
		}
	}
	draft, env := aPullRequest(t, released, "true ,,", "cmd/main.go")
	stop := aScript(t, ".github/workflows/test.yaml", nil, func(job string, s step) bool { return job == "merge-checks" && s.Name == hold })

	_, output, _ := draft.start(t, env)
	printed, _, passed := stop.start(t, nil)

	// Require the draft named by the output the step reads, and the step to fail the run
	if !strings.Contains("\n"+output, "\nlong=false\n") || passed {
		t.Errorf("state = %q, hold = %t\n%s, want long=false and the hold to fail", output, passed, printed)
	}
	// Require the check to run beside skipped jobs and the step to run for every draft
	if check.If != "${{ !cancelled() }}" || held != "${{ needs.ready.result == 'success' && needs.ready.outputs.long != 'true' }}" { //nolint:misspell // GitHub spells it so
		t.Errorf("merge-checks runs if %q and holds if %q, want it to run always and hold where long is not true", check.If, held)
	}
}

// The Remote-SSH probe leaves a draft out and starts once the pull request is ready for review, as every long job does.
func TestTheRemoteSSHProbeWaitsForAReadyPullRequest(t *testing.T) {
	const probe = root + "/.github/workflows/remote-ssh.yaml"
	data, err := os.ReadFile(probe)
	// Stop when the workflow stays unread
	if err != nil {
		t.Fatalf("Setup: read %s = %v", probe, err)
	}
	var doc struct {
		On struct {
			PullRequest struct {
				Types []string `yaml:"types"`
			} `yaml:"pull_request"`
		} `yaml:"on"`
		Jobs map[string]struct {
			If string `yaml:"if"`
		} `yaml:"jobs"`
	}
	// Stop when the workflow holds no YAML
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("Setup: decode %s = %v", probe, err)
	}

	// Require a run at the moment the pull request is ready
	if types := doc.On.PullRequest.Types; !slices.Contains(types, "ready_for_review") || !slices.Contains(types, "synchronize") {
		t.Errorf("%s runs on %v, want synchronize and ready_for_review among them", probe, types)
	}
	// Look at each job
	for name, job := range doc.Jobs {
		// Require it to leave a draft out
		if job.If != "github.event.pull_request.draft != true" {
			t.Errorf("%s %s runs if %q, want a draft left out", probe, name, job.If)
		}
	}
}

// A pull request boots VMs on macOS where it asks for every suite, or for the VM suite with a change to the macOS driver,
// so the few macOS runners hold the changes only they can judge.
func TestAPullRequestBootsMacOSForItsDriver(t *testing.T) {
	for name, tt := range map[string]struct{ state, file, want string }{
		"vm suite":                 {"false ,verify:vm,", "cmd/main.go", "vm-mac=false\n"},
		"vm suite with the driver": {"false ,verify:vm,", "internal/vm/vz_darwin.go", "vm-mac=true\n"},
		"driver alone":             {"false ,,", "internal/vm/vz_darwin.go", "vm-mac=false\n"},
		"every suite":              {"false ,verify:all,", "cmd/main.go", "vm-mac=true\n"},
	} {
		t.Run(name, func(t *testing.T) {
			s, env := aPullRequest(t, contributed, tt.state, tt.file)

			printed, output, passed := s.start(t, env)

			// Require macOS to follow the label and the driver
			if !passed || !strings.Contains(output, tt.want) {
				t.Errorf("state = %t\n%s%s, want %q", passed, output, printed, tt.want)
			}
		})
	}
}

// A release goes out once a run with every suite is green on the code its tag names, and stays held otherwise.
func TestAReleaseWaitsForEverySuiteOnItsCode(t *testing.T) {
	for name, tt := range map[string]struct {
		tree string
		want bool
	}{
		"same code":  {"tree", true},
		"other code": {"elsewhere", false},
	} {
		t.Run(name, func(t *testing.T) {
			s := aScript(t, ".github/workflows/publish.yaml", map[string]string{"gh": `case "$*" in
*/git/commits/tagged*) echo tree ;;
*/git/commits/tested*) echo ` + tt.tree + ` ;;
*event=pull_request*) echo "tested https://example.com/run/1" ;;
*/runs*) ;;
*) echo "unexpected: $*" >&2; exit 1 ;;
esac
`}, func(job string, _ step) bool { return job == "tested" })

			printed, _, passed := s.start(t, map[string]string{"BRANCH": "release", "GITHUB_REF_NAME": "v1.2.3", "GITHUB_SHA": "tagged"})

			// Require the release held to its own code
			if passed != tt.want {
				t.Errorf("tested = %t\n%s, want %t", passed, printed, tt.want)
			}
		})
	}
}

// The VM suites start once the image is built, beside the image's own check, and the required check waits for each of
// them by name, so an early start never lets an image that fails its check through.
func TestTheVMSuitesStartBesideTheImagesCheck(t *testing.T) {
	data, err := os.ReadFile(workflow)
	// Stop when the workflow stays unread
	if err != nil {
		t.Fatalf("Setup: read %s = %v", workflow, err)
	}
	var doc struct {
		Jobs map[string]struct {
			Needs []string `yaml:"needs"`
		} `yaml:"jobs"`
	}
	// Stop when the workflow holds no YAML
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("Setup: decode %s = %v", workflow, err)
	}
	const build, check = "vm-image", "vm-image-check"
	required := doc.Jobs["merge-checks"].Needs

	// Require the required check to name the image's check
	if !slices.Contains(required, check) {
		t.Errorf("%s merge-checks needs %v, want %s among them", workflow, required, check)
	}
	// Look at each job that boots the image
	for _, suite := range []string{"hcs", "unix", "unix-macos"} {
		needs := doc.Jobs[suite].Needs
		// Require it to wait for the image alone, and the required check to wait for it
		if !slices.Contains(needs, build) || slices.Contains(needs, check) || !slices.Contains(required, suite) {
			t.Errorf("%s %s needs %v and merge-checks needs %v, want %s without %s and %s held", workflow, suite, needs, required, build, check, suite)
		}
	}
}

// allowedSkips hands back the expression that names the jobs the required check lets a run skip.
func allowedSkips(t *testing.T) string {
	t.Helper()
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
	return skips
}

// The required check lets a run skip the image's check only where the ready job leaves the VM suites out, in the one
// term that names them together, so a run that boots VMs always waits for it.
func TestTheImagesCheckIsSkippedWithTheVMSuitesAlone(t *testing.T) {
	const term = "needs.ready.outputs.vm != 'true' && 'hcs, unix, vm-image-check,' || ''"

	skips := allowedSkips(t)

	// Require the shared term, and the image's check in no other
	if !strings.Contains(skips, term) || strings.Count(skips, "vm-image-check") != 1 {
		t.Errorf("%s merge-checks allows the skips %q, want vm-image-check in %q alone", workflow, skips, term)
	}
}

// The required check asks the ready job whether the run holds every suite, so what runs and what a release waits for
// never differ.
func TestTheRequiredCheckReadsWhatTheReadyJobDecided(t *testing.T) {
	skips := allowedSkips(t)

	// Require the ready job's word alone, and nothing read from the event again
	if !strings.Contains(skips, "needs.ready.outputs.every != 'true'") || strings.Contains(skips, "github.") {
		t.Errorf("%s merge-checks allows the skips %q, want them to follow the ready job's every output alone", workflow, skips)
	}
}

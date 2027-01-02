package suites_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// gating is what decides whether a job runs and whether its failure counts.
type gating struct {
	If       string `yaml:"if"`
	Needs    any    `yaml:"needs"`
	Tolerant any    `yaml:"continue-on-error"`
	Uses     string `yaml:"uses"`
	Steps    []struct {
		Name     string `yaml:"name"`
		Tolerant any    `yaml:"continue-on-error"`
	} `yaml:"steps"`
}

// theGating reads what gates each job of a workflow.
func theGating(t *testing.T, file string) map[string]gating {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, ".github/workflows", file))
	// Stop when the workflow stays unread
	if err != nil {
		t.Fatalf("Setup: read %s = %v", file, err)
	}
	var doc struct {
		Jobs map[string]gating `yaml:"jobs"`
	}
	// Stop when the workflow holds no YAML
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("Setup: decode %s = %v", file, err)
	}
	return doc.Jobs
}

// A release turns stable once its image's tag stands and the whole smoke test succeeds: the promotion needs both and
// keeps GitHub's own rule that everything it needs succeeds, which a status function in its condition replaces.
func TestThePromotionNeedsTheImageTagAndTheSmoke(t *testing.T) {
	jobs := theGating(t, "publish.yaml")
	promote := jobs["promote"]
	needs, _ := promote.Needs.([]any)

	// Require the promotion to need the image's tag and the job that runs the smoke test
	if !slices.Contains(needs, any("current")) || !slices.Contains(needs, any("smoke")) || !strings.HasSuffix(jobs["smoke"].Uses, "/smoke.yaml") {
		t.Errorf("promote needs %v, smoke uses %q, want the image's tag and the smoke test", promote.Needs, jobs["smoke"].Uses)
	}
	// Require the condition to read the tag alone
	if promote.If != "${{ !contains(github.ref_name, '-rc.') }}" {
		t.Errorf("promote runs if %q, want it to read the tag alone", promote.If)
	}
}

// A release's VM image turns current, the image o3s update looks up, before the smoke test, so the smoke updates a home
// the way a user does and the promotion offers a release whose image is in place: the job that moves the tag follows the
// release alone, and the smoke needs it.
func TestTheSmokeFollowsTheImageTurningCurrent(t *testing.T) {
	jobs := theGating(t, "publish.yaml")
	current, smoke := jobs["current"], jobs["smoke"]

	// Require the move of the image's tag to follow the published release alone, with GitHub's own rule that it succeeds
	if current.Needs != "release" || current.If != "" {
		t.Errorf("current needs %v and runs if %q, want the release and no condition", current.Needs, current.If)
	}
	// Require the smoke to wait for the tag, with the same rule
	if smoke.Needs != "current" || smoke.If != "" {
		t.Errorf("smoke needs %v and runs if %q, want the image's tag and no condition", smoke.Needs, smoke.If)
	}
}

// A release whose VM image's tag fails to move opens an issue, the way a failed smoke test or promotion does: the
// report needs the move and runs on its failure.
func TestAFailedImageTagOpensAnIssue(t *testing.T) {
	report := theGating(t, "publish.yaml")["report"]
	needs, _ := report.Needs.([]any)

	// Require the report to wait for the move of the image's tag and to run where it fails
	if !slices.Contains(needs, any("current")) || !strings.Contains(report.If, "needs.current.result == 'failure'") {
		t.Errorf("report needs %v and runs if %q, want the image's tag among its needs and its failure in its condition", report.Needs, report.If)
	}
}

// The issue of a release that stops names the step that stopped it, and that a failed tag or smoke test leaves the
// release a pre-release.
func TestTheReportNamesTheStepThatStoppedTheRelease(t *testing.T) {
	const held = "so the release stays a pre-release"
	for name, tt := range map[string]struct {
		current, smoke, step string
		held                 bool
	}{
		"image's tag": {"failure", "skipped", "the move of its VM image's tag", true},
		"smoke test":  {"success", "failure", "its smoke test", true},
		"promotion":   {"success", "success", "its promotion to the latest release", false},
	} {
		t.Run(name, func(t *testing.T) {
			s := aScript(t, ".github/workflows/publish.yaml", nil, func(job string, s step) bool { return job == "report" && s.ID == "failure" })

			printed, output, passed := s.start(t, map[string]string{"CURRENT": tt.current, "RUN": "https://example.com/run/1", "SMOKE": tt.smoke, "TAG": "v1.2.3"})

			// Require the step in the title, and the hold where the release stays a pre-release
			if !passed || !strings.Contains(output, "title=Release v1.2.3 fails "+tt.step+"\n") || strings.Contains(output, held) != tt.held {
				t.Errorf("failure = %t\n%s%s, want %q and held %t", passed, output, printed, tt.step, tt.held)
			}
		})
	}
}

// A night's revision of the VM image turns current only once the smoke test of it succeeds: the job that moves the tag
// needs the smoke, which needs the revision's build, and the move keeps GitHub's own rule that its needs succeed, so a
// failed, skipped or canceled test leaves homes on the image they take.
func TestANightlyRevisionTurnsCurrentOnceItsSmokePasses(t *testing.T) {
	jobs := theGating(t, "vm-image-nightly.yaml")
	current, smoke := jobs["current"], jobs["smoke"]
	currentNeeds, _ := current.Needs.([]any)
	smokeNeeds, _ := smoke.Needs.([]any)

	// Require the move to need the smoke and to keep GitHub's own rule that it succeeds
	if !slices.Contains(currentNeeds, any("smoke")) || current.If != "" {
		t.Errorf("current needs %v and runs if %q, want the smoke among its needs and no condition", current.Needs, current.If)
	}
	// Require the smoke to test the night's revision
	if !slices.Contains(smokeNeeds, any("image")) || !strings.HasSuffix(smoke.Uses, "/smoke.yaml") {
		t.Errorf("smoke needs %v and uses %q, want the image among its needs and the smoke test", smoke.Needs, smoke.Uses)
	}
}

// Every job of the smoke test counts: each runs without a condition, so none is skipped while the others succeed, and
// each of its failures fails the whole.
func TestEveryJobOfTheSmokeCounts(t *testing.T) {
	jobs := theGating(t, "smoke.yaml")

	// Require the job that updates a filled home
	if _, ok := jobs["update"]; !ok {
		t.Error("smoke.yaml holds no update job")
	}
	// Look at each job
	for name, job := range jobs {
		// Require the job to run on every release and its failure to count
		if job.If != "" || job.Tolerant != nil {
			t.Errorf("%s runs if %q and continues on error %v, want neither", name, job.If, job.Tolerant)
		}
		// Require the failure of each step to count
		for _, s := range job.Steps {
			// Turn away a step whose failure passes
			if s.Tolerant != nil {
				t.Errorf("step %q of %s continues on error, want its failure to count", s.Name, name)
			}
		}
	}
}

// The smoke test updates a home from the newest stable release below the tag's version, whatever order the releases
// come in, and stops where the tag follows none.
func TestTheSmokeUpdatesFromTheLastStableRelease(t *testing.T) {
	for name, tt := range map[string]struct {
		stable, version, want string
		passes                bool
	}{
		"stable release":                   {`1.9.0\n1.10.0\n1.2.0`, "1.10.1", "1.10.0", true},
		"release candidate":                {`1.9.0\n1.10.0`, "1.10.1-rc.2", "1.10.0", true},
		"release that is the latest":       {`1.10.1\n1.10.0\n1.9.0`, "1.10.1", "1.10.0", true},
		"release with a newer one beside":  {`1.11.0\n1.10.0`, "1.10.1", "1.10.0", true},
		"release that no stable one leads": {`1.11.0`, "1.10.1", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			s := aScript(t, ".github/workflows/smoke.yaml", map[string]string{"gh": "printf '" + tt.stable + "\\n'\n"},
				func(job string, s step) bool { return job == "tag" && s.ID == "from" })

			printed, output, passed := s.start(t, map[string]string{"VERSION": tt.version})

			// Require the release wanted, or the stop
			if passed != tt.passes || strings.TrimPrefix(strings.TrimSpace(output), "version=") != tt.want {
				t.Errorf("from %s = %q, %t\n%s\nwant %q, %t", tt.version, output, passed, printed, tt.want, tt.passes)
			}
		})
	}
}

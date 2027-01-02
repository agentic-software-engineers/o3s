package suites_test

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// night is the workflow that starts the night's full run.
const night = ".github/workflows/night.yaml"

// The night names main's commit as due while nothing else holds the runners, and a release hands on only the night that
// came due during it.
func TestTheNightIsDue(t *testing.T) {
	const url = "https://example.com/run/1"
	for name, tt := range map[string]struct {
		event, releases, nights, today, going string
		due                                   bool
	}{
		"on schedule":                                {event: "schedule", nights: "1", due: true},
		"on schedule after a full run of today":      {event: "schedule", nights: "1", today: url, due: true},
		"on schedule during a release":               {event: "schedule", nights: "1", releases: url},
		"on schedule during a full run":              {event: "schedule", nights: "1", today: url, going: url},
		"after a release that held it":               {event: "push", nights: "1", due: true},
		"after a release, during another":            {event: "push", nights: "1", releases: url},
		"after a release, before the night":          {event: "push", nights: "0"},
		"after a release, with the day's run behind": {event: "push", nights: "1", today: url},
	} {
		t.Run(name, func(t *testing.T) {
			s := aScript(t, night, map[string]string{"gh": `case "$*" in
*/publish.yaml/runs*) echo "` + tt.releases + `" ;;
*/night.yaml/runs*event=schedule*) echo ` + tt.nights + ` ;;
*/test.yaml/runs*head_sha=newest*) echo "` + tt.going + `" ;;
*/test.yaml/runs*created=*) echo "` + tt.today + `" ;;
*/commits/main*) echo newest ;;
*) echo "unexpected: $*" >&2; exit 1 ;;
esac
`}, func(_ string, s step) bool { return s.ID == "due" })

			printed, output, passed := s.start(t, map[string]string{
				"GITHUB_EVENT_NAME": tt.event, "GITHUB_RUN_ID": "12", "GITHUB_STEP_SUMMARY": filepath.Join(s.dir, "summary"),
			})

			// Require main's commit named only where the night is due
			if !passed || strings.Contains(output, "commit=newest\n") != tt.due {
				t.Errorf("due = %t, %q\n%s, want due %t", passed, output, printed, tt.due)
			}
		})
	}
}

// The night starts the check workflow on main, and leaves code alone that a full run of today proved.
func TestTheNightStartsWhatTodayLeftUnproven(t *testing.T) {
	for name, tt := range map[string]struct{ green, want string }{
		"unproven": {"", "workflow run test.yaml --repo " + repo + " --ref main\n"},
		"proven":   {"https://example.com/run/1", ""},
	} {
		t.Run(name, func(t *testing.T) {
			s := aScript(t, night, map[string]string{"gh": `echo "$*" >> "$RUNNER_TEMP/calls"` + "\n"},
				func(_ string, s step) bool { return s.Name == "Start the full run" })

			printed, _, passed := s.start(t, map[string]string{"GREEN": tt.green, "GITHUB_STEP_SUMMARY": filepath.Join(s.dir, "summary")})

			// Require the one run started, or none
			if calls := s.calls(t); !passed || calls != tt.want {
				t.Errorf("start = %t, called %q\n%s, want %q", passed, calls, printed, tt.want)
			}
		})
	}
}

// A release looks for the held night once every other job of it is done, however they ended, so no night is lost to a
// release that fails.
func TestAReleaseHandsTheNightOn(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(root, ".github", "workflows", "publish.yaml"))
	// Stop when the workflow stays unread
	if err != nil {
		t.Fatalf("Setup: read publish.yaml = %v", err)
	}
	var doc struct {
		Jobs map[string]struct {
			If    string `yaml:"if"`
			Needs any    `yaml:"needs"`
		} `yaml:"jobs"`
	}
	// Stop when the workflow holds no YAML
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("Setup: decode publish.yaml = %v", err)
	}
	last := doc.Jobs["night"]
	needs, _ := last.Needs.([]any)

	// Require the job to run however the others end
	if !strings.Contains(last.If, "always()") {
		t.Errorf("publish.yaml night runs if %q, want always()", last.If)
	}
	// Look at each other job
	for _, job := range slices.Sorted(maps.Keys(doc.Jobs)) {
		// Require the night to wait for it
		if job != "night" && !slices.Contains(needs, any(job)) {
			t.Errorf("publish.yaml night needs %v, want %s among them", needs, job)
		}
	}
}

package suites_test

import (
	"strings"
	"testing"
)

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

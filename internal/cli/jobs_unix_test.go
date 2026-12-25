//go:build unix

package cli

import (
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/job"
)

// A home on this machine runs its jobs on the machine's own Docker, and a home whose VM a driver runs leaves them to
// its VM's.
func TestJobsRunOnTheHomesOwnDocker(t *testing.T) {
	cases := map[string]struct {
		engine string
		want   job.Transport
	}{
		"a home on the machine": {homes.Process, job.Host{}},
		"a home in its VM":      {homes.CloudHypervisor, nil},
	}
	// Check every engine
	for name, c := range cases {
		got := jobsOn(homes.Record{Engine: c.engine})

		// Report another transport
		if got != c.want {
			t.Errorf("%s: jobsOn() = %#v, want %#v", name, got, c.want)
		}
	}
}

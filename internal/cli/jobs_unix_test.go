//go:build unix

package cli

import (
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/job"
)

// A home on this machine runs its jobs on the machine's own Docker.
func TestJobsOfAHomeOnTheMachineRunOnItsDocker(t *testing.T) {
	got, err := jobsOn(homes.Record{Engine: homes.Process})

	// Require the machine's Docker
	if err != nil || got != (job.Host{}) {
		t.Errorf("jobsOn() = %#v, %v, want %#v", got, err, job.Host{})
	}
}

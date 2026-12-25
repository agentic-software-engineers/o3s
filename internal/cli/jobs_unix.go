//go:build unix

package cli

import (
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/job"
)

// jobsOn is the Docker a home's host jobs run on: the machine's own for a home on the machine, and the VM's, which its
// driver offers, for a home whose VM a driver runs.
func jobsOn(r homes.Record) job.Transport {
	// Leave the jobs of a home in its VM to the VM's Docker
	if r.Driven() {
		return nil
	}
	return job.Host{}
}

//go:build linux || darwin || windows || js

package cli

import (
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/job"
)

// jobsOn is the Docker a home's host jobs run on: the VM's, through the driver that runs it, for a home whose VM a
// driver runs, and the machine's own otherwise.
func jobsOn(r homes.Record) (job.Transport, error) {
	// Run the jobs of a home in its VM on the VM's Docker
	if r.Driven() {
		d, err := driverOf(r)
		// Hand back an engine whose driver this system lacks
		if err != nil {
			return nil, err
		}
		return job.VM{Machine: d, Name: r.VM()}, nil
	}
	return machineJobs(), nil
}

//go:build unix

package cli

import (
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/job"
)

// jobsOn is the Docker a home's host jobs run on: the machine's own for a home on the machine. A home in a VM runs no
// host jobs yet.
func jobsOn(r homes.Record) job.Transport {
	// Run no host jobs for a home in a VM
	if r.Driven() {
		return nil
	}
	return job.Host{}
}

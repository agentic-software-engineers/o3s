//go:build !unix

package cli

import (
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/job"
)

// jobsOn is the Docker a home's host jobs run on. Every home on this system runs in a VM, which runs no host jobs yet.
func jobsOn(homes.Record) job.Transport {
	return nil
}

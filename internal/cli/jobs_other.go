//go:build !unix

package cli

import (
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/job"
)

// jobsOn is the Docker a home's host jobs run on, the VM's on a system whose every home runs in its VM.
func jobsOn(homes.Record) job.Transport {
	return nil
}

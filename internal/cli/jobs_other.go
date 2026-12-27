//go:build !unix

package cli

import "github.com/agentic-software-engineers/o3s/internal/job"

// machineJobs is the Docker of this machine for a home on the machine, which this system leaves to each home's VM.
func machineJobs() job.Transport {
	return nil
}

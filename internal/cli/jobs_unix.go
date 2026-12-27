//go:build unix

package cli

import "github.com/agentic-software-engineers/o3s/internal/job"

// machineJobs is the Docker of this machine, which runs the jobs of a home on the machine.
func machineJobs() job.Transport {
	return job.Host{}
}

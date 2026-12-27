package cli

import (
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// cageRoutes carries the cage's agent, dns, job and proxy sockets to the cage's own services on the host.
var cageRoutes = map[relay.Service]relay.Service{relay.Agent: relay.Agent, relay.DNS: relay.DNS, relay.Job: relay.Job, relay.Proxy: relay.Proxy}

// jobRoutes carries a host job's proxy and dns sockets, named as the cage's are, to the job's services on the host.
var jobRoutes = map[relay.Service]relay.Service{relay.DNS: relay.JobDNS, relay.Proxy: relay.JobProxy}

// newHostForward builds the command that runs inside a home's VM and carries the connections of its cage, or of its
// host jobs, to the host.
func newHostForward() *cobra.Command {
	var job bool
	c := &cobra.Command{
		Use:   "forward <folder>",
		Short: "Carry the connections on the sockets in the folder to the host, until a signal arrives",
		Args:  usage(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			routes := cageRoutes
			// Carry the sockets to the host job's services where the flag asks for them
			if job {
				routes = jobRoutes
			}
			return forwardHere(ctx, args[0], routes)
		},
	}
	c.Flags().BoolVar(&job, "job", false, "Carry the sockets to the services of the host job that runs in this VM")
	return c
}

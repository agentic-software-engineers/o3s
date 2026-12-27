package relay

import (
	"fmt"
	"time"
)

// defaultWait is how long a connection into a VM waits for the VM to take it when the transport leaves the time empty.
const defaultWait = 5 * time.Second

// The vsock ports on which the host serves each service to a VM, one for each, above the ports only a privileged
// process may take.
const (
	// ReadyPort carries the VM's word that it is up.
	ReadyPort uint32 = 2410
	// ProxyPort carries the cage's web traffic.
	ProxyPort uint32 = 2411
	// DNSPort carries the cage's name lookups.
	DNSPort uint32 = 2412
	// SSHPort carries the editor's shell to the cage.
	SSHPort uint32 = 2413
	// BuildProxyPort carries the web traffic of the builds that make the cage's image.
	BuildProxyPort uint32 = 2414
	// BuildDNSPort carries the name lookups of those builds.
	BuildDNSPort uint32 = 2415
	// AgentPort carries the cage's SSH agent connections.
	AgentPort uint32 = 2416
	// JobPort carries the cage's calls for a host job.
	JobPort uint32 = 2417
	// JobProxyPort carries the web traffic of a host job that runs in the VM.
	JobProxyPort uint32 = 2418
	// JobDNSPort carries the name lookups of that job.
	JobDNSPort uint32 = 2419
)

// vsockPorts maps every service to its vsock port.
var vsockPorts = map[Service]uint32{
	Agent: AgentPort, BuildDNS: BuildDNSPort, BuildProxy: BuildProxyPort, DNS: DNSPort, Job: JobPort, JobDNS: JobDNSPort,
	JobProxy: JobProxyPort, Proxy: ProxyPort, Ready: ReadyPort, SSH: SSHPort,
}

// VsockPort is the vsock port on which the host serves the service to a VM.
func VsockPort(s Service) (uint32, error) {
	port, ok := vsockPorts[s]
	// Turn away a service outside the relay's set
	if !ok {
		return 0, fmt.Errorf("%w: %q", ErrUnknownService, s)
	}
	return port, nil
}

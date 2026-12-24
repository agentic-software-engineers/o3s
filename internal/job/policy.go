package job

import (
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/proxy"
)

// jobReason is the reason the hosts of a job's policy stand in its allowlist.
const jobReason = "job"

// policy is what one phase of a job may reach: the job's hosts on their ports alone, each with the secrets its bindings
// hold in the phase. The proxy and DNS of the phase's container follow it.
type policy struct {
	hosts   *config.Config
	secrets map[string][]proxy.Secret
}

// newPolicy makes the policy of one phase of a job, with each secret's value from the values the host decrypted.
func newPolicy(j config.Job, phase string, values map[string]string) policy {
	p := policy{hosts: &config.Config{}, secrets: map[string][]proxy.Secret{}}
	// List every host of the job, needed while its container runs
	for _, h := range j.Hosts {
		p.hosts.Hosts = append(p.hosts.Hosts, config.Host{Name: h.Name, Ports: h.Ports, NeededBy: config.NeededBy{Run: []string{jobReason}}})
	}
	// Bind each secret that holds in the phase to its host
	for _, s := range j.Secrets {
		// Pass over a binding of the other phase
		if !s.In(phase) {
			continue
		}
		sites := s.Inject
		// Carry the secret in the headers where the binding names no sites
		if len(sites) == 0 {
			sites = []string{proxy.Header}
		}
		p.secrets[s.Host] = append(p.secrets[s.Host], proxy.Secret{
			Name: s.Name, Value: values[s.Name], Sites: sites, Methods: s.Methods, Paths: s.Paths, Ports: s.Ports,
		})
	}
	return p
}

// Rule hands back the job's host that lets a host through on a port, over TCP alone.
func (p policy) Rule(network, host string, port int) (string, bool) {
	return p.hosts.Rule(config.Run, network, host, port)
}

// NameRule hands back the job's host that holds a name.
func (p policy) NameRule(name string) (string, bool) {
	return p.hosts.NameRule(config.Run, name)
}

// Secrets hands back the secrets the job's host binds in the phase.
func (p policy) Secrets(rule string) []proxy.Secret {
	return p.secrets[rule]
}

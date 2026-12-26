package hostd

import (
	"crypto/x509"
	"log/slog"
	"path/filepath"

	"github.com/agentic-software-engineers/o3s/internal/approval"
	"github.com/agentic-software-engineers/o3s/internal/audit"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/host"
	"github.com/agentic-software-engineers/o3s/internal/job"
	"github.com/agentic-software-engineers/o3s/internal/jobhost"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/release"
)

// jobs makes the handler of the cage's job calls from the handler of the cage's proxy. The host reaches a project's
// origin through that proxy, trusting the system's roots and the proxy's CA, since the proxy tunnels the TLS of a host
// the home binds no secret to and answers with its own CA for one it binds, and presents the home's marker, so the
// secret the home binds to the origin's host goes along. Each phase runs on the transport the options name, from the pinned cage and bridge
// images, its plan kept in the home's state, and the home runs no host jobs while the options name no transport or
// the proxy's CA fails to read.
func jobs(p Place, transport job.Transport, asker approval.Asker, rec *audit.Recorder, log *slog.Logger) func(relay.Handler) relay.Handler {
	return func(proxy relay.Handler) relay.Handler {
		marker := host.Marker(p.Home)
		ca, caErr := host.LoadCA(host.CAFile(paths.Proxy()))
		roots, err := x509.SystemCertPool()
		// Start from an empty pool on a system whose roots fail to read
		if err != nil {
			roots = x509.NewCertPool()
		}
		// Trust the proxy's CA where it reads
		if caErr == nil {
			roots.AddCert(ca.Leaf)
		}
		repos := job.Git{HTTP: jobhost.ProxyClient(proxy, roots)}
		o := jobhost.Options{
			Home:       p.Home,
			Copies:     filepath.Join(p.State, "jobs", "copies"),
			Repos:      repos,
			Credential: &job.Credential{Username: config.DefaultUsername, Password: marker},
			Asker:      asker,
			Audit:      rec,
			Log:        log,
		}
		// Run the home's jobs where it names a transport and its CA reads
		if transport != nil && caErr == nil {
			o.Runner = func(trail audit.Trail) jobhost.Runner {
				return job.New(job.Options{
					Home:        p.Home,
					State:       filepath.Join(p.State, "jobs", "plans"),
					Transport:   transport,
					Repos:       repos,
					CageImage:   home.ImageRef(release.CageImage),
					BridgeImage: home.ImageRef(release.BridgeImage),
					CA:          ca,
					Marker:      marker,
					Env:         home.ProxyEnv(),
					Trust:       home.TrustVariables(),
					Log:         log,
					Audit:       trail,
				})
			}
		}
		return jobhost.New(o).Handle
	}
}

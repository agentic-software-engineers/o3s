package hostd

import (
	"crypto/tls"
	"crypto/x509"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/agekey"
	"github.com/agentic-software-engineers/o3s/internal/approval"
	"github.com/agentic-software-engineers/o3s/internal/audit"
	"github.com/agentic-software-engineers/o3s/internal/broker"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/host"
	"github.com/agentic-software-engineers/o3s/internal/job"
	"github.com/agentic-software-engineers/o3s/internal/jobhost"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/release"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
	"github.com/agentic-software-engineers/o3s/internal/sops"
)

// jobs makes the handler of the cage's job calls from the handler of the cage's proxy. The host reaches a project's
// origin through that proxy, trusting the system's roots and the proxy's CA, since the proxy tunnels the TLS of a host
// the home binds no secret to and answers with its own CA for one it binds. It presents the marker of the secret the
// home binds to the origin's host, so the secret goes along. Each phase runs on the transport the options name, and
// the home runs no host jobs while the options name no transport or the proxy's CA fails to read.
func jobs(p Place, key string, transport job.Transport, asker approval.Asker, rec *audit.Recorder, log *slog.Logger) func(relay.Handler) relay.Handler {
	return func(proxy relay.Handler) relay.Handler {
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
			Credential: originCredential(p.Home),
			Asker:      asker,
			Audit:      rec,
			Log:        log,
		}
		// Run the home's jobs where it names a transport and its CA reads
		if transport != nil && caErr == nil {
			o.Runner = func(trail audit.Trail) jobhost.Runner {
				return job.New(jobOptions(p, key, transport, repos, ca, trail, log))
			}
		}
		return jobhost.New(o).Handle
	}
}

// jobOptions are the options of one phase's runner, which records the phase on the trail: the pinned cage and bridge
// images, the plan kept in the home's state, the home's marker key, from which each secret's marker derives as the
// cage's does, and the home's age keys, which open the job's encrypted files on the host.
func jobOptions(p Place, key string, transport job.Transport, repos job.Repos, ca *tls.Certificate, trail audit.Trail, log *slog.Logger) job.Options {
	return job.Options{
		Home:        p.Home,
		State:       filepath.Join(p.State, "jobs", "plans"),
		Transport:   transport,
		Repos:       repos,
		CageImage:   home.ImageRef(release.CageImage),
		BridgeImage: home.ImageRef(release.BridgeImage),
		CA:          ca,
		MarkerKey:   key,
		Decrypter:   sops.Values{Tool: sops.Ensured{}, Keys: agekey.Dir(p.Name)},
		Env:         home.ProxyEnv(),
		Trust:       home.TrustVariables(),
		Log:         log,
		Audit:       trail,
	}
}

// originCredential names what the host presents to the origin on a host: the username and the marker git's helper in
// the cage answers for the host, by the home's settings and the list of its filled secrets as they stand, and nothing
// for a host the helper serves none of.
func originCredential(homeDir string) func(host string) *job.Credential {
	return func(host string) *job.Credential {
		c, err := config.Load(homeDir)
		// Present nothing while the settings fail to read
		if err != nil {
			return nil
		}
		markers, err := secrets.ReadFilled(filepath.Join(homeDir, secrets.FilledFile))
		// Present nothing while the list fails to read
		if err != nil {
			return nil
		}
		user, marker, ok := broker.New(c, markers, time.Now()).GitCredential(host)
		// Present nothing for a host git's helper serves none of
		if !ok {
			return nil
		}
		return &job.Credential{Username: user, Password: marker}
	}
}

package service

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"log/slog"
	"net"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/agentic-software-engineers/o3s/internal/audit"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/dns"
	"github.com/agentic-software-engineers/o3s/internal/grants"
	"github.com/agentic-software-engineers/o3s/internal/host"
	"github.com/agentic-software-engineers/o3s/internal/proxy"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/tokenscopes"
)

// Options are what the service serves the cage with.
type Options struct {
	// Live is the live view of the home's allowlist and secrets.
	Live *Live
	// CA is the file that holds the proxy's CA, its key and then its cert.
	CA string
	// MarkerKey is the home's key, from which the marker the cage sends in place of each secret derives.
	MarkerKey string
	// Transport carries the cage's connections to the service.
	Transport relay.Transport
	// Build carries the connections of the builds that make the cage's image, and the builds go unserved while it is
	// empty.
	Build relay.Transport
	// Log takes the service's log lines.
	Log *slog.Logger
	// Agent serves the cage's SSH agent connections, which go unserved while it is empty.
	Agent relay.Handler
	// Audit records every decision, its start and its stop, and the service records nothing while it is empty.
	Audit *audit.Recorder
	// Resolver finds the addresses of a listed name, and the system's does where it is empty.
	Resolver proxy.Resolver
	// Roots are the CAs the proxy trusts a host's certificate by, and the system's where it is empty.
	Roots *x509.CertPool
	// Upstream lists the nameservers, and the host's own do where it is empty.
	Upstream dns.Upstream
	// Dial reaches an address the proxy checked, and a plain dialer does where it is empty.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
	// Job makes the handler of the cage's job calls from the handler of the cage's own proxy, which reaches the hosts the
	// home lists for the cage, and the cage's job calls go unserved while it is empty.
	Job func(proxy relay.Handler) relay.Handler
	// Listening hears once every socket of the cage and of the builds listens, where the options name it.
	Listening func()
}

// Serve runs the proxy and the DNS behind the relay with the live view of the home's files, until the context ends. A
// grants file that fails to read, or a socket that fails to listen at the start, ends it with that failure.
func Serve(ctx context.Context, o Options) error {
	// Discard the log lines while the options leave the log empty
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	// Ask the host's own nameservers while the options leave the upstream empty
	if o.Upstream == nil {
		o.Upstream = dns.System()
	}
	live, rec := o.Live, o.Audit
	keep, err := openGrants(live.files.Grants)
	// Refuse to start without the grants, as the sign-ins' endpoints would open without a keep for their tokens
	if err != nil {
		return err
	}
	rec.Start()
	defer rec.Stop()
	live.follow((&signIns{keep: keep, rec: rec, log: o.Log}).follow)
	ca, err := host.LoadCA(o.CA)
	// Carry every host sealed while the CA fails to read
	if err != nil {
		o.Log.Error("CA unreadable, carrying every host sealed", "err", err)
	}
	signedIn := func() []proxy.SignIn { return live.latest().SignIns(config.Run) }
	scoped := noteScopes(live.files.Scopes, o.Log)
	run, runProxy, closeRun := phase(o, live.In(config.Run), rec.In(config.Run), ca, o.Transport, relay.Proxy, relay.DNS, signedIn, keep, scoped)
	defer closeRun()
	// Serve the cage its SSH agent where the options name one
	if o.Agent != nil {
		_ = run.Handle(relay.Agent, o.Agent)
	}
	// Serve the cage's job calls beside its proxy where the options name a handler
	if o.Job != nil {
		_ = run.Handle(relay.Job, o.Job(runProxy))
	}
	relays := []*relay.Relay{run}
	// Serve the builds on a transport of their own where the options name one
	if o.Build != nil {
		build, _, closeBuild := phase(o, live.In(config.Build), rec.In(config.Build), ca, o.Build, relay.BuildProxy, relay.BuildDNS, nil, nil, scoped)
		defer closeBuild()
		relays = append(relays, build)
	}
	g, ctx := errgroup.WithContext(ctx)
	// Serve each phase behind its own relay
	for _, r := range relays {
		g.Go(func() error { return r.Serve(ctx) })
	}
	// Tell the caller once every relay listens, where the options ask for it
	if o.Listening != nil {
		g.Go(func() error {
			// Wait for each relay in turn
			for _, r := range relays {
				// Go on once the relay listens, or stop once the service ends first
				select {
				case <-r.Listening():
				case <-ctx.Done():
					return nil
				}
			}
			o.Listening()
			return nil
		})
	}
	return g.Wait()
}

// noteScopes hands back what notes the scopes the forge names for each secret in the record at the path, with a log
// line for a record that fails to read or to write, and nothing where the home names no record.
func noteScopes(path string, log *slog.Logger) func(secret, host, header string) {
	// Note no scopes where the home names no record
	if path == "" {
		return nil
	}
	r, err := tokenscopes.Open(path, time.Now)
	// Name a record that fails to read, which starts anew
	if err != nil {
		log.Error("scopes unreadable, starting anew", "err", err)
	}
	return func(secret, host, header string) {
		// Name a record that fails to write, which keeps the scopes it held
		if err := r.Note(secret, host, header); err != nil {
			log.Error("scopes unwritable", "secret", secret, "err", err)
		}
	}
}

// phase makes one phase's proxy and DNS behind a relay of their own, recording their decisions on the phase's trail,
// with the sign-ins and the grants the phase serves and what notes the scopes the forge names, and hands back the
// relay, the proxy's handler, and what closes the proxy once the relay is done.
func phase(o Options, policy Phase, trail audit.Trail, ca *tls.Certificate, t relay.Transport, proxyService, dnsService relay.Service, signedIn func() []proxy.SignIn, keep *grants.Keep, scoped func(secret, host, header string)) (*relay.Relay, relay.Handler, func()) {
	p := proxy.New(proxy.Options{
		Policy: policy, Dial: o.Dial, Resolver: o.Resolver, Log: o.Log, Audit: trail,
		CA: ca, Roots: o.Roots, MarkerKey: o.MarkerKey, Secrets: policy.Secrets, Pins: policy.Pins, SignIns: signedIn, Grants: keep,
		Scopes: scoped,
	})
	d := dns.New(dns.Options{Policy: policy, Upstream: o.Upstream, Log: o.Log, Audit: trail})
	r := relay.New(t)
	_ = r.Handle(proxyService, p.Handle)
	_ = r.Handle(dnsService, d.Handle)
	return r, p.Handle, func() { _ = p.Close() }
}

package jobhost

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"net/url"

	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// proxyName is the name a client asks the proxy's handler by, which reaches the handler whatever it names.
const proxyName = "proxy.o3s.internal"

// ProxyClient is a web client whose every connection goes through the proxy's handler, as a tunnel the handler opens
// to the host a request names, and which trusts a host's certificate by the roots, the proxy's CA among them.
func ProxyClient(proxy relay.Handler, roots *x509.CertPool) *http.Client {
	return &http.Client{Transport: &http.Transport{
		Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: proxyName}),
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			client, server := net.Pipe()
			go proxy(context.WithoutCancel(ctx), server)
			return client, nil
		},
		TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
	}}
}

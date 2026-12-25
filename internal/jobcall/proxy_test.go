package jobcall_test

import (
	"bufio"
	"context"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/jobcall"
)

// tunnel stands in for the home's proxy: it takes one CONNECT, notes the host it names, and carries the connection
// on to the server.
func tunnel(server string, asked chan<- string) func(context.Context, net.Conn) {
	return func(ctx context.Context, c net.Conn) {
		defer c.Close()
		br := bufio.NewReader(c)
		req, err := http.ReadRequest(br)
		// Drop a connection that opens with no request
		if err != nil {
			return
		}
		asked <- req.Method + " " + req.Host
		var d net.Dialer
		up, err := d.DialContext(ctx, "tcp", server)
		// Drop a tunnel whose server stays out of reach
		if err != nil {
			return
		}
		defer up.Close()
		_, _ = io.WriteString(c, "HTTP/1.1 200 Connection established\r\n\r\n")
		go func() { _, _ = io.Copy(up, br) }()
		_, _ = io.Copy(c, up)
	}
}

// The client reaches a remote through the proxy's handler alone, by a tunnel to the remote's host, and trusts the
// remote by the roots it is given.
func TestProxyClientReachesARemoteThroughTheProxy(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, fixture.Reply)
	}))
	defer server.Close()
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	asked := make(chan string, 1)
	c := jobcall.ProxyClient(tunnel(server.Listener.Addr().String(), asked), roots)
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://"+fixture.Host+"/", nil)

	resp, err := c.Do(req)

	// Stop on a request that fails
	if err != nil {
		t.Fatalf("Do() = %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	// Require the remote's answer through a tunnel to its host
	if string(body) != fixture.Reply || <-asked != http.MethodConnect+" "+fixture.Host+":443" {
		t.Errorf("Do() = %q, want the remote's answer through a tunnel to %s", body, fixture.Host)
	}
}

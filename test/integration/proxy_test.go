//go:build integration

package integration_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/broker"
	"github.com/agentic-software-engineers/o3s/internal/certtest"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
	"github.com/agentic-software-engineers/o3s/test/stacktest"
)

// serverPolicy opens both test hosts on their port, the echo host with the fixture's secret in a header.
func serverPolicy() string {
	return fmt.Sprintf(`{"hosts": [
  {"name": %q, "ports": [%d], "secrets": [{"name": %q, "inject": ["header"]}], "neededBy": {"run": ["user"]}},
  {"name": %q, "ports": [%d], "neededBy": {"run": ["user"]}}
]}`, fixture.EchoHost, fixture.ServerPort, fixture.Secret, fixture.MirrorHost, fixture.ServerPort)
}

// url names a path on a test host.
func url(host, path string) string {
	return "https://" + host + ":" + strconv.Itoa(fixture.ServerPort) + path
}

// hashOf is the hash the test server answers for a token.
func hashOf(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// probe runs the probe in the cage of the home's test in a mode against a URL and hands back what it printed.
func probe(t *testing.T, mode, target string) (string, error) {
	t.Helper()
	out, err := stacktest.Exec(t, "cage", stacktest.ProbePath, "-ca", stacktest.ProbeCA, "-secret", fixture.Secret, mode, target)
	return strings.TrimSpace(out), err
}

// aSecret stores the secret's value in the secrets file the host process reads.
func aSecret(t *testing.T, name, value string) {
	t.Helper()
	path, err := secrets.Path()
	// Stop when the secrets file's place stays unknown
	if err != nil {
		t.Fatalf("Setup: secrets.Path = %v", err)
	}
	store, err := secrets.Load(path)
	// Stop when the secrets file fails to read
	if err != nil {
		t.Fatalf("Setup: secrets.Load = %v", err)
	}
	// Stop when the secret stays unstored
	if _, err := store.Set(name, value); err != nil {
		t.Fatalf("Setup: Set = %v", err)
	}
	// Stop when the secrets file stays unwritten
	if err := store.Save(path); err != nil {
		t.Fatalf("Setup: Save = %v", err)
	}
}

// A .NET client accepts the certificate the proxy shows for a secret's host by the checks its HttpClient runs by
// default, the chain to the system's trust store, the name and the validity, so the traits the proxy's own tests pin
// hold for a client outside Go's TLS stack too.
func TestADotnetClientAcceptsTheProxysCertificate(t *testing.T) {
	stacktest.ATestServer(t, fixture.ServerAddress, fixture.ServerPort, fixture.EchoHost, fixture.MirrorHost)
	aCage(t, serverPolicy())
	aSecret(t, fixture.Secret, fixture.TokenValue)
	stacktest.ADotnetProbeIn(t, "cage")

	deadline := time.Now().Add(15 * time.Second)
	// Ask again until the host process holds the secret, whose host the proxy then intercepts, or the time runs out
	for {
		out, err := stacktest.Exec(t, "cage", stacktest.DotnetProbePath, url(fixture.EchoHost, "/token"))
		// Stop once the host answers over the certificate the proxy issued
		if err == nil && strings.HasPrefix(out, "200 ") && strings.Contains(out, stacktest.ProxyIssuer) {
			return
		}
		// Report a probe that keeps failing once the time runs out
		if time.Now().After(deadline) {
			t.Fatalf("the .NET probe = %v\n%s\nwant 200 over a certificate %s issued", err, out, stacktest.ProxyIssuer)
		}
		time.Sleep(time.Second)
	}
}

// The proxy carries a gRPC call through the interception a secret's host takes, carries the WebSocket kubectl exec
// opens both through that interception and through a plain tunnel, and swaps the secret in for its own host alone.
func TestTheProxyCarriesGRPCWebSocketsAndSecretsToTheirHost(t *testing.T) {
	caPEM, _ := stacktest.ATestServer(t, fixture.ServerAddress, fixture.ServerPort, fixture.EchoHost, fixture.MirrorHost)
	aCage(t, serverPolicy())
	aSecret(t, fixture.Secret, fixture.TokenValue)
	stacktest.AProbeIn(t, "cage", caPEM)
	// Keep the test that holds the home, which every subtest's probe runs in
	home := t
	list, err := stacktest.Exec(t, "cage", "cat", broker.FilledFile)
	var marker string
	// Take the marker on the secret's own line
	for line := range strings.Lines(list) {
		// Keep the marker the secret's line names
		if m, ok := strings.CutPrefix(strings.TrimSpace(line), fixture.Secret+"="); ok {
			marker = m
		}
	}
	// Stop when the secret's marker stays unread
	if err != nil || marker == "" {
		t.Fatalf("Setup: the cage's list = %q, %v, want the marker of %s", list, err, fixture.Secret)
	}

	t.Run("swaps the secret in for its own host", func(t *testing.T) {
		deadline := time.Now().Add(15 * time.Second)
		// Ask again until the host process holds the secret or the time runs out
		for {
			out, err := probe(home, "token", url(fixture.EchoHost, "/token"))
			// Stop once the host receives the secret
			if err == nil && out == hashOf(fixture.TokenValue) {
				return
			}
			// Report a host that keeps receiving something else once the time runs out
			if time.Now().After(deadline) {
				t.Fatalf("the secret's host received %q, %v, want the hash of the secret", out, err)
			}
			time.Sleep(time.Second)
		}
	})

	t.Run("leaves the marker in place for another host", func(t *testing.T) {
		out, err := probe(home, "token", url(fixture.MirrorHost, "/token"))

		// Require the marker as the cage sent it
		if err != nil || out != hashOf(strings.TrimSpace(marker)) {
			t.Errorf("the other host received %q, %v, want the hash of the marker", out, err)
		}
	})

	t.Run("carries a gRPC call", func(t *testing.T) {
		_, err := probe(home, "grpc", url(fixture.EchoHost, "/echo.Echo/Say"))

		// Require the call answered over HTTP/2 with its status
		if err != nil {
			t.Errorf("gRPC through the proxy = %v, want the message back with status 0", err)
		}
	})

	// The probe's exec stands in for kubectl until an e2e test runs kubectl against a cluster
	t.Run("carries kubectl exec's subprotocol and channels through the interception", func(t *testing.T) {
		_, err := probe(home, "exec", url(fixture.EchoHost, "/exec"))

		// Require the subprotocol both ways and the input back on the output channel
		if err != nil {
			t.Errorf("exec through the interception = %v, want the subprotocol and the input back", err)
		}
	})

	t.Run("carries kubectl exec's subprotocol and channels through a plain tunnel", func(t *testing.T) {
		_, err := probe(home, "exec", url(fixture.MirrorHost, "/exec"))

		// Require the subprotocol both ways and the input back on the output channel
		if err != nil {
			t.Errorf("exec through a plain tunnel = %v, want the subprotocol and the input back", err)
		}
	})
}

// certPolicy opens both test hosts on their port, the echo host with the fixture's secret shown as the client
// certificate.
func certPolicy() string {
	return fmt.Sprintf(`{"hosts": [
  {"name": %q, "ports": [%d], "secrets": [{"name": %q, "inject": ["cert"]}], "neededBy": {"run": ["user"]}},
  {"name": %q, "ports": [%d], "neededBy": {"run": ["user"]}}
]}`, fixture.EchoHost, fixture.ServerPort, fixture.Secret, fixture.MirrorHost, fixture.ServerPort)
}

// A host that asks for a client certificate answers the cage through the entry whose secret holds one, and turns the
// cage away through an entry that carries none, so the certificate comes from the proxy.
func TestTheProxyShowsTheClientCertificateTheSecretHolds(t *testing.T) {
	id, clients := certtest.CA(t)
	caPEM, _ := stacktest.AClientCertTestServer(t, clients, fixture.ServerAddress, fixture.ServerPort, fixture.EchoHost, fixture.MirrorHost)
	aCage(t, certPolicy())
	aSecret(t, fixture.Secret, string(certtest.PEM(t, id)))
	stacktest.AProbeIn(t, "cage", caPEM)
	// Keep the test that holds the home, which every subtest's probe runs in
	home := t

	t.Run("answers through the entry with the certificate", func(t *testing.T) {
		deadline := time.Now().Add(15 * time.Second)
		// Ask again until the host process holds the secret or the time runs out
		for {
			_, err := probe(home, "token", url(fixture.EchoHost, "/token"))
			// Stop once the host answers
			if err == nil {
				return
			}
			// Report a host that keeps turning the cage away once the time runs out
			if time.Now().After(deadline) {
				t.Fatalf("the host that asks for a client certificate answered %v, want 200", err)
			}
			time.Sleep(time.Second)
		}
	})

	t.Run("turns the cage away through the entry without one", func(t *testing.T) {
		out, err := probe(home, "token", url(fixture.MirrorHost, "/token"))

		// Require the request turned away
		if err == nil {
			t.Errorf("the host answered %q through the entry without a certificate, want it turned away", out)
		}
	})
}

package stacktest

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/certtest"
	"github.com/agentic-software-engineers/o3s/test/stacktest/wire"
)

// systemBundles are the places a system keeps its CA bundle.
var systemBundles = []string{
	"/etc/ssl/certs/ca-certificates.crt",
	"/etc/pki/tls/certs/ca-bundle.crt",
	"/etc/ssl/cert.pem",
}

// ATestServer serves the suite's test hosts on the address and port for the length of the test, under a CA of the
// test's own, and points the host process the test starts at a bundle that trusts that CA beside the system's. It
// hands back the CA as PEM, for the clients in the cage to trust, and the port it listens on, which a port of 0 leaves
// to the system.
//
// The machine has to hold the address and resolve every name to it, as a CI step sets up on the runner.
func ATestServer(tb testing.TB, address string, port int, names ...string) ([]byte, int) {
	tb.Helper()
	return aTestServer(tb, nil, address, port, names)
}

// AClientCertTestServer serves the suite's test hosts as ATestServer does, and takes a connection only from a client
// that shows a certificate the pool trusts.
func AClientCertTestServer(tb testing.TB, clients *x509.CertPool, address string, port int, names ...string) ([]byte, int) {
	tb.Helper()
	return aTestServer(tb, clients, address, port, names)
}

// aTestServer serves the suite's test hosts, asking every client for a certificate the pool trusts where it holds one.
func aTestServer(tb testing.TB, clients *x509.CertPool, address string, port int, names []string) ([]byte, int) {
	tb.Helper()
	ca, _ := certtest.CA(tb)
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ca.Certificate[0]})
	trustBeside(tb, caPEM)
	var lc net.ListenConfig
	l, err := lc.Listen(tb.Context(), "tcp", net.JoinHostPort(address, strconv.Itoa(port)))
	// Stop when the address stays out of the machine's reach, naming the step that adds it
	if err != nil {
		tb.Fatalf("Setup: listen on %s, which the machine holds once sudo ip addr add %s/32 dev lo: %v", address, address, err)
	}
	srv := &http.Server{
		Handler:           testHandler(),
		ReadHeaderTimeout: 10 * time.Second,
		TLSConfig: &tls.Config{
			Certificates: []tls.Certificate{leafFor(tb, ca, names)},
			NextProtos:   []string{"h2", "http/1.1"},
			MinVersion:   tls.VersionTLS12,
		},
	}
	// Ask every client for a certificate the pool trusts
	if clients != nil {
		srv.TLSConfig.ClientAuth = tls.RequireAndVerifyClientCert
		srv.TLSConfig.ClientCAs = clients
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = srv.ServeTLS(l, "", "")
	}()
	tb.Cleanup(func() {
		_ = srv.Shutdown(context.WithoutCancel(tb.Context()))
		<-done
	})
	return caPEM, l.Addr().(*net.TCPAddr).Port
}

// trustBeside points the processes the test starts at a bundle of the system's CAs and the one given.
func trustBeside(tb testing.TB, caPEM []byte) {
	tb.Helper()
	var system []byte
	// Take the first bundle the system keeps
	for _, path := range systemBundles {
		data, err := os.ReadFile(path)
		// Take a bundle the system holds
		if err == nil {
			system = data
			break
		}
	}
	path := filepath.Join(tb.TempDir(), "ca-bundle.crt")
	// Stop when the bundle stays unwritten
	if err := os.WriteFile(path, append(append(system, '\n'), caPEM...), 0o644); err != nil {
		tb.Fatalf("Setup: write the CA bundle: %v", err)
	}
	tb.Setenv("SSL_CERT_FILE", path)
}

// leafFor signs a server certificate for the names with the CA.
func leafFor(tb testing.TB, ca tls.Certificate, names []string) tls.Certificate {
	tb.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	// Stop when the key fails to generate
	if err != nil {
		tb.Fatalf("Setup: GenerateKey = %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		DNSNames:     names,
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.Leaf, &key.PublicKey, ca.PrivateKey)
	// Stop when the certificate fails to sign
	if err != nil {
		tb.Fatalf("Setup: CreateCertificate = %v", err)
	}
	return tls.Certificate{Certificate: [][]byte{der, ca.Certificate[0]}, PrivateKey: key}
}

// testHandler answers the suite's probes: a gRPC unary call over HTTP/2, a command run over the WebSocket kubectl exec
// opens, and the hash of the token a request carries.
func testHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /echo.Echo/Say", echoGRPC)
	mux.HandleFunc("GET /exec", execOverWebSocket)
	mux.HandleFunc("GET /token", hashToken)
	return mux
}

// echoGRPC echoes a gRPC message back with the status trailer gRPC ends a call with.
func echoGRPC(w http.ResponseWriter, r *http.Request) {
	// Turn away a call off HTTP/2 or in another content type
	if r.ProtoMajor != 2 || r.Header.Get("Content-Type") != "application/grpc" {
		http.Error(w, "gRPC rides HTTP/2 as application/grpc", http.StatusUnsupportedMediaType)
		return
	}
	msg, err := wire.ReadGRPCMessage(r.Body)
	// Turn away a message that fails to arrive whole
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/grpc")
	w.Header().Set("Trailer", "Grpc-Status")
	_, _ = w.Write(wire.GRPCMessage(msg))
	w.Header().Set("Grpc-Status", "0")
}

// execOverWebSocket stands in for a cluster's API answering kubectl exec, until an e2e test runs kubectl against a
// cluster. It switches to a WebSocket only in the subprotocol kubectl asks for and names that subprotocol back, opens
// with the empty message on the output channel that tells the client the streams are ready, and answers the input it
// reads on the output channel.
func execOverWebSocket(w http.ResponseWriter, r *http.Request) {
	// Turn away a handshake other than an upgrade in the subprotocol
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") || r.Header.Get("Sec-WebSocket-Protocol") != wire.Protocol {
		http.Error(w, "want a WebSocket upgrade in "+wire.Protocol, http.StatusBadRequest)
		return
	}
	c, rw, err := http.NewResponseController(w).Hijack()
	// Give up on a connection the server keeps
	if err != nil {
		return
	}
	defer c.Close()
	_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + wire.Accept(r.Header.Get("Sec-WebSocket-Key")) + "\r\n" +
		"Sec-WebSocket-Protocol: " + wire.Protocol + "\r\n\r\n")
	// Stop when the answer or the opening message fails to leave
	if wire.WriteFrame(rw, wire.Stdout, nil, false) != nil || rw.Flush() != nil {
		return
	}
	channel, input, err := wire.ReadFrame(rw.Reader)
	// Stop when the client's input fails to arrive on its channel
	if err != nil || channel != wire.Stdin {
		return
	}
	_ = wire.WriteFrame(c, wire.Stdout, input, false)
}

// hashToken answers the hash of the token a request carries, which stays apart from the token itself in what the
// proxy masks on the way back.
func hashToken(w http.ResponseWriter, r *http.Request) {
	sum := sha256.Sum256([]byte(r.Header.Get("X-Token")))
	w.Header().Set("Content-Type", "text/plain")
	_, _ = io.WriteString(w, hex.EncodeToString(sum[:])) //nolint:gosec // a hex digest, plain text a page shows as it stands
}

// Command probe runs inside the cage and asks one of the suite's test servers through the proxy the cage names, in the
// way a tool there does: a gRPC call, a command run over the WebSocket kubectl exec opens, or a request that carries
// the marker of a secret on the cage's list as its token.
//
//	probe -ca FILE [-secret NAME] grpc|exec|token URL
package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/broker"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
	"github.com/agentic-software-engineers/o3s/test/stacktest/wire"
)

// message is what the probe sends and expects back.
const message = "hello through the proxy"

// timeout bounds every exchange with a server.
const timeout = 30 * time.Second

// errUsage reports a command line outside the probe's modes.
var errUsage = errors.New("usage: probe -ca FILE [-secret NAME] grpc|exec|token URL")

func main() {
	// Report a failure with a failing status
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "probe:", err)
		os.Exit(1)
	}
}

// run asks the server the way the mode names and prints what it answered.
func run(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("probe", flag.ContinueOnError)
	caFile := fs.String("ca", "", "a PEM file of the test servers' CA, trusted beside the system's")
	secret := fs.String("secret", "", "the secret whose marker the token mode sends")
	// Hand back flags that fail to parse
	if err := fs.Parse(args); err != nil {
		return err
	}
	// Turn away a command line other than a mode and a URL
	if fs.NArg() != 2 {
		return errUsage
	}
	roots, err := trust(*caFile)
	// Hand back a CA that fails to read
	if err != nil {
		return err
	}
	// Ask the way the mode names
	switch fs.Arg(0) {
	case "grpc":
		return callGRPC(fs.Arg(1), roots, out)
	case "exec":
		return execOverWebSocket(fs.Arg(1), roots, out)
	case "token":
		return sendToken(fs.Arg(1), roots, *secret, out)
	}
	return errUsage
}

// trust reads the system's CAs and the one in the file.
func trust(caFile string) (*x509.CertPool, error) {
	roots, err := x509.SystemCertPool()
	// Hand back a system pool that fails to read
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(caFile)
	// Hand back a CA file that fails to read
	if err != nil {
		return nil, err
	}
	// Turn away a file whose contents read as other than a certificate
	if !roots.AppendCertsFromPEM(data) {
		return nil, fmt.Errorf("%s holds no certificate", caFile)
	}
	return roots, nil
}

// client asks through the proxy the environment names, over the protocols given.
func client(roots *x509.CertPool, protos []string) *http.Client {
	tr := &http.Transport{
		Proxy:             http.ProxyFromEnvironment,
		TLSClientConfig:   &tls.Config{RootCAs: roots, NextProtos: protos, MinVersion: tls.VersionTLS12},
		ForceAttemptHTTP2: protos[0] == "h2",
	}
	// Keep a connection that asks for HTTP/1.1 on it
	if protos[0] != "h2" {
		tr.TLSNextProto = map[string]func(string, *tls.Conn) http.RoundTripper{}
	}
	return &http.Client{Transport: tr}
}

// callGRPC makes a unary gRPC call over HTTP/2 and requires the message back with a status of success.
func callGRPC(url string, roots *x509.CertPool, out io.Writer) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(wire.GRPCMessage([]byte(message))))
	// Hand back a request that fails to build
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/grpc")
	req.Header.Set("Te", "trailers")
	resp, err := client(roots, []string{"h2"}).Do(req)
	// Hand back a call that fails to go through
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	got, err := wire.ReadGRPCMessage(resp.Body)
	// Hand back an answer that fails to arrive whole
	if err != nil {
		return fmt.Errorf("read the answer over HTTP/%d: %w", resp.ProtoMajor, err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	// Turn away an answer off HTTP/2, another message, or a status other than success
	if resp.ProtoMajor != 2 || string(got) != message || resp.Trailer.Get("Grpc-Status") != "0" {
		return fmt.Errorf("answer over HTTP/%d = %q with grpc-status %q, want %q over HTTP/2 with 0", resp.ProtoMajor, got, resp.Trailer.Get("Grpc-Status"), message)
	}
	_, err = fmt.Fprintln(out, string(got))
	return err
}

// execOverWebSocket opens the WebSocket kubectl exec opens, standing in for kubectl until an e2e test runs it against
// a cluster. It requires the subprotocol named back and the opening message on the output channel, sends its message
// on the input channel and requires it back on the output channel.
func execOverWebSocket(url string, roots *x509.CertPool, out io.Writer) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	// Hand back a request that fails to build
	if err != nil {
		return err
	}
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Sec-WebSocket-Version", "13")
	req.Header.Set("Sec-WebSocket-Key", wire.Key())
	req.Header.Set("Sec-WebSocket-Protocol", wire.Protocol)
	resp, err := client(roots, []string{"http/1.1"}).Do(req)
	// Hand back a handshake that fails to go through
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	conn, ok := resp.Body.(io.ReadWriteCloser)
	// Turn away an answer other than the switch to the subprotocol
	if resp.StatusCode != http.StatusSwitchingProtocols || !ok || resp.Header.Get("Sec-WebSocket-Protocol") != wire.Protocol {
		return fmt.Errorf("handshake = %s in %q, want 101 in %s", resp.Status, resp.Header.Get("Sec-WebSocket-Protocol"), wire.Protocol)
	}
	channel, opening, err := wire.ReadFrame(conn)
	// Turn away a start other than the empty message on the output channel
	if err != nil || channel != wire.Stdout || len(opening) != 0 {
		return fmt.Errorf("opening = %d, %q, want an empty message on %d: %w", channel, opening, wire.Stdout, err)
	}
	// Hand back input that fails to leave
	if err := wire.WriteFrame(conn, wire.Stdin, []byte(message), true); err != nil {
		return err
	}
	channel, got, err := wire.ReadFrame(conn)
	// Turn away an answer that fails to arrive, arrives off the output channel or differs
	if err != nil || channel != wire.Stdout || string(got) != message {
		return fmt.Errorf("answer = %d, %q, want %d, %q: %w", channel, got, wire.Stdout, message, err)
	}
	_, err = fmt.Fprintln(out, string(got))
	return err
}

// sendToken sends the marker of the secret the cage's list names as a token and prints what the server answers.
func sendToken(url string, roots *x509.CertPool, secret string, out io.Writer) error {
	markers, err := secrets.ReadFilled(cmp.Or(os.Getenv(broker.FilledVariable), broker.FilledFile))
	// Hand back a list that fails to read
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	// Hand back a request that fails to build
	if err != nil {
		return err
	}
	req.Header.Set("X-Token", markers[secret])
	resp, err := client(roots, []string{"h2", "http/1.1"}).Do(req)
	// Hand back a request that fails to go through
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	// Turn away an answer that fails to arrive or fails
	if err != nil || resp.StatusCode != http.StatusOK {
		return fmt.Errorf("answer = %s, %q, want 200: %w", resp.Status, body, err)
	}
	_, err = fmt.Fprintln(out, string(body))
	return err
}

package stacktest

import (
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"strconv"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/certtest"
)

// A test server that asks for a client certificate answers a client that shows one the pool trusts, and turns away a
// client that shows none.
func TestAClientCertTestServerAnswersTheClientItTrusts(t *testing.T) {
	id, clients := certtest.CA(t)
	caPEM, port := AClientCertTestServer(t, clients, "127.0.0.1", 0, "localhost")
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(caPEM)
	url := "https://localhost:" + strconv.Itoa(port) + "/token"
	tests := map[string]struct {
		shown  []tls.Certificate
		answer bool
	}{
		"with the certificate": {shown: []tls.Certificate{id}, answer: true},
		"without one":          {},
	}
	// Ask with each client
	for name, tt := range tests {
		c := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, Certificates: tt.shown, MinVersion: tls.VersionTLS12}}}

		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
		resp, err := c.Do(req)

		// Close the answer that came
		if err == nil {
			_ = resp.Body.Close()
		}
		// Require an answer of 200 to the trusted client alone
		if got := err == nil && resp.StatusCode == http.StatusOK; got != tt.answer {
			t.Errorf("GET %s %s answered = %v (%v), want %v", url, name, got, err, tt.answer)
		}
	}
}

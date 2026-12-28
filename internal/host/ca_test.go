package host

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/proxy"
)

// aCA makes a CA in a folder of its own, with a key small enough for a quick test.
func aCA(t *testing.T) string {
	t.Helper()
	old := keyBits
	keyBits = 1024
	t.Cleanup(func() { keyBits = old })
	dir := filepath.Join(t.TempDir(), "o3s")
	// Stop when the CA stays unmade
	if _, err := CA(dir); err != nil {
		t.Fatalf("CA() = %v", err)
	}
	return dir
}

// The CA lands in a folder for its owner alone, the key for its owner and the public cert for every reader.
func TestCAWritesItsFilesWithTheirModes(t *testing.T) {
	dir := aCA(t)

	modes := map[string]os.FileMode{".": 0o700, "ca.pem": 0o600, "ca.crt": 0o644}

	// Check every file's mode
	for name, want := range modes {
		info, err := os.Stat(filepath.Join(dir, name))
		// Report a file that is missing or open to others than it should be
		if err != nil || info.Mode().Perm() != want {
			t.Errorf("%s: %v, mode %v, want %v", name, err, info.Mode().Perm(), want)
		}
	}
}

// The cert is a CA that signs the proxy's leaf certs, which end the chain.
func TestCAIsARootThatSignsLeavesAlone(t *testing.T) {
	dir := aCA(t)
	data, err := os.ReadFile(CertFile(dir))
	// Stop when the cert fails to read
	if err != nil {
		t.Fatalf("ReadFile() = %v", err)
	}
	block, _ := pem.Decode(data)

	cert, err := x509.ParseCertificate(block.Bytes)

	// Stop when the cert fails to parse
	if err != nil {
		t.Fatalf("ParseCertificate() = %v", err)
	}
	// Require a root CA with a path length of zero, so every certificate below it is a leaf
	if !cert.IsCA || cert.MaxPathLen != 0 || !cert.MaxPathLenZero {
		t.Errorf("cert IsCA %v, MaxPathLen %d, want a CA with path length 0", cert.IsCA, cert.MaxPathLen)
	}
	// Require the usages a signing root needs
	if cert.KeyUsage != x509.KeyUsageCertSign|x509.KeyUsageCRLSign {
		t.Errorf("cert KeyUsage = %v, want cert and CRL signing", cert.KeyUsage)
	}
	// Require the name the proxy's CA carries
	if got := cert.Subject.String(); got != "CN=Egress Proxy CA,O=o3s" {
		t.Errorf("cert subject = %q, want CN=Egress Proxy CA,O=o3s", got)
	}
}

// The CA starts as far back as every certificate the proxy signs with it, so each one starts within the CA's time.
func TestCAStartsAsFarBackAsItsCertificates(t *testing.T) {
	dir := aCA(t)
	signed := time.Now()
	data, err := os.ReadFile(CertFile(dir))
	// Stop when the cert fails to read
	if err != nil {
		t.Fatalf("ReadFile() = %v", err)
	}
	block, _ := pem.Decode(data)

	cert, err := x509.ParseCertificate(block.Bytes)

	// Stop when the cert fails to parse
	if err != nil {
		t.Fatalf("ParseCertificate() = %v", err)
	}
	// Require the CA to start no later than a certificate the proxy signs with it from now on, in the whole seconds a
	// certificate carries
	if earliest := signed.Add(-proxy.Backdate).Truncate(time.Second); cert.NotBefore.After(earliest) {
		t.Errorf("CA starts %v, want no later than %v", cert.NotBefore, earliest)
	}
}

// The proxy reads one file that holds the key first and the cert after it.
func TestCAPemHoldsTheKeyThenTheCert(t *testing.T) {
	dir := aCA(t)
	data, err := os.ReadFile(CAFile(dir))
	// Stop when the file fails to read
	if err != nil {
		t.Fatalf("ReadFile() = %v", err)
	}

	key, rest := pem.Decode(data)
	cert, _ := pem.Decode(rest)

	// Require the key, then the cert
	if key == nil || cert == nil || key.Type != "PRIVATE KEY" || cert.Type != "CERTIFICATE" {
		t.Errorf("ca.pem holds %v then %v, want a private key then a certificate", key, cert)
	}
}

// A second run keeps the CA it made, so the cage's trust stays valid.
func TestCAKeepsWhatItMade(t *testing.T) {
	dir := aCA(t)
	before, _ := os.ReadFile(CAFile(dir))

	made, err := CA(dir)

	after, _ := os.ReadFile(CAFile(dir))
	// Require the CA kept and reported as such
	if err != nil || made || !bytes.Equal(before, after) {
		t.Errorf("CA() again = %v, %v, kept %v, want the CA kept", made, err, bytes.Equal(before, after))
	}
}

// The CA's file holds the key pair a TLS server loads straight from it.
func TestCAFileHoldsTheKeyPairTLSLoads(t *testing.T) {
	dir := aCA(t)
	data, _ := os.ReadFile(CAFile(dir))

	_, err := tls.X509KeyPair(data, data)

	// Require the key pair to load
	if err != nil {
		t.Errorf("X509KeyPair(CAFile) = %v, want the CA's key pair", err)
	}
}

// The cert the builds read lands in a folder of its own, beside nothing of the CA's key.
func TestShareCertHandsOnTheCertAlone(t *testing.T) {
	dir := aCA(t)
	shared := filepath.Join(t.TempDir(), "cert")

	err := ShareCert(dir, shared)

	entries, _ := os.ReadDir(shared)
	want, _ := os.ReadFile(CertFile(dir))
	got, _ := os.ReadFile(CertFile(shared))
	// Require the cert as the CA holds it, and alone in its folder
	if err != nil || len(entries) != 1 || !bytes.Equal(want, got) {
		t.Errorf("ShareCert() = %v, folder holds %d entries, cert matches %v, want the cert alone", err, len(entries), bytes.Equal(want, got))
	}
}

// A machine that lacks the CA yet leaves the shared folder empty.
func TestShareCertLeavesAMachineWithoutACA(t *testing.T) {
	shared := filepath.Join(t.TempDir(), "cert")

	err := ShareCert(filepath.Join(t.TempDir(), "o3s"), shared)

	_, stat := os.Stat(CertFile(shared))
	// Require no failure and no cert
	if err != nil || stat == nil {
		t.Errorf("ShareCert() = %v, stat = %v, want no failure and no cert", err, stat)
	}
}

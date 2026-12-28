// Package host prepares the machine an o3s home runs on: the proxy's CA, the cage's confinement and the values compose reads.
package host

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"os"
	"path/filepath"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/proxy"
)

// keyBits is the size of the CA's RSA key.
var keyBits = 4096

// CAFile is the file in a folder that holds the proxy's CA, its key and then its cert.
func CAFile(dir string) string {
	return filepath.Join(dir, "ca.pem")
}

// CertFile is the file in a folder that holds the proxy's CA cert alone, which the cage trusts.
func CertFile(dir string) string {
	return filepath.Join(dir, "ca.crt")
}

// LoadCA reads the proxy's CA, its key pair, from the file that holds its key and then its cert.
func LoadCA(file string) (*tls.Certificate, error) {
	data, err := os.ReadFile(file)
	// Hand back a file that fails to read
	if err != nil {
		return nil, err
	}
	ca, err := tls.X509KeyPair(data, data)
	// Hand back a key pair that fails to load
	if err != nil {
		return nil, err
	}
	return &ca, nil
}

// CA makes the proxy's CA in a folder once, keeps what the folder holds, and reports whether it made a new one.
func CA(dir string) (bool, error) {
	// Keep the folder for its owner alone, as an earlier run may have left it otherwise
	if err := paths.Private(dir); err != nil {
		return false, err
	}
	pemPath, crtPath := CAFile(dir), CertFile(dir)
	made := false
	// Make the CA where the folder lacks one
	if missing(pemPath) {
		key, cert, err := newCA()
		// Hand back a CA that fails to make
		if err != nil {
			return false, err
		}
		// Hand back a CA that stays unwritten
		if err := atomicfile.Write(pemPath, append(key, cert...), 0o600); err != nil {
			return false, err
		}
		// Hand back a public cert that stays unwritten
		if err := atomicfile.Write(crtPath, cert, 0o644); err != nil {
			return false, err
		}
		made = true
	}
	// Derive the public cert from the CA where it went missing
	if missing(crtPath) {
		cert, err := certOf(pemPath)
		// Hand back a CA whose cert fails to read
		if err != nil {
			return made, err
		}
		// Hand back a public cert that stays unwritten
		if err := atomicfile.Write(crtPath, cert, 0o644); err != nil {
			return made, err
		}
	}
	// Let the cage read the public cert, whatever mode it had
	if err := os.Chmod(crtPath, 0o644); err != nil { //nolint:gosec // the cage trusts this public cert, so every reader may read it
		return made, err
	}
	return made, nil
}

// ShareCert hands the CA's public cert from the CA's folder to a folder that holds that cert alone, where the CA holds
// one, so a reader of that folder meets the cert apart from the CA's key.
func ShareCert(from, to string) error {
	cert, err := os.ReadFile(CertFile(from))
	// Leave the folder as it is where the machine holds no CA yet
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	// Hand back a cert that fails to read
	if err != nil {
		return err
	}
	// Hand back a folder that fails to appear
	if err := os.MkdirAll(to, 0o755); err != nil { //nolint:gosec // the folder holds the public cert alone, which every reader may read
		return err
	}
	return atomicfile.Write(CertFile(to), cert, 0o644)
}

// newCA makes a self-signed root that signs leaf certs alone, as PEM blocks of its key and cert.
func newCA() ([]byte, []byte, error) {
	key, err := rsa.GenerateKey(rand.Reader, keyBits)
	// Hand back a key that fails to make
	if err != nil {
		return nil, nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	// Hand back a serial that fails to draw
	if err != nil {
		return nil, nil, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{Organization: []string{"o3s"}, CommonName: "Egress Proxy CA"},
		NotBefore:             now.Add(-proxy.Backdate),
		NotAfter:              now.AddDate(10, 0, 0),
		IsCA:                  true,
		BasicConstraintsValid: true,
		MaxPathLen:            0,
		MaxPathLenZero:        true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	// Hand back a cert that fails to sign
	if err != nil {
		return nil, nil, err
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(key)
	// Hand back a key that fails to encode
	if err != nil {
		return nil, nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8}), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), nil
}

// certOf reads the cert block from the file that holds the CA.
func certOf(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	// Hand back a CA that fails to read
	if err != nil {
		return nil, err
	}
	// Look at every block for the cert
	for block, rest := pem.Decode(data); block != nil; block, rest = pem.Decode(rest) {
		// Take the cert block
		if block.Type == "CERTIFICATE" {
			return pem.EncodeToMemory(block), nil
		}
	}
	return nil, fmt.Errorf("%s holds no certificate", path)
}

// missing reports whether a file is absent.
func missing(path string) bool {
	_, err := os.Stat(path)
	return errors.Is(err, fs.ErrNotExist)
}

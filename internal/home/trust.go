package home

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/devcontainer"
)

// TrustCert is where the trust feature keeps the proxy's CA it installs, inside the stack's folder, slash-separated.
const TrustCert = "o3s-trust/ca.crt"

// TrustCA hands the proxy's CA at the path given to the home's trust feature, where it differs from the one the feature
// holds, and leaves the feature as it is where the machine holds no CA yet.
func TrustCA(dir, cert string) error {
	data, err := os.ReadFile(cert)
	// Leave the feature as it is where the machine holds no CA yet
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	// Hand back a CA that fails to read
	if err != nil {
		return err
	}
	file := filepath.Join(dir, stackDir, filepath.FromSlash(TrustCert))
	// Keep a CA the feature holds already
	if have, err := os.ReadFile(file); err == nil && bytes.Equal(have, data) {
		return nil
	}
	return writeFile(file, data)
}

// trusted hands back a config with the trust feature among its features and first in its install order.
func trusted(data []byte) ([]byte, error) {
	c, err := devcontainer.Parse(data)
	// Hand back a config that fails to parse
	if err != nil {
		return nil, err
	}
	c.Trust()
	return c.Pack(), nil
}

// The stack's files of variables: the ones tools read their trusted CAs from, and the ones that point tools at the
// proxy.
const (
	trustFile = "trust.env"
	proxyFile = "proxy.env"
)

// TrustVariables names the variables tools read their trusted CAs from ahead of the system store, as the stack's trust
// file lists them, in its order.
func TrustVariables() []string {
	var names []string
	// Take the name of every assignment
	for _, entry := range assigned(trustFile) {
		name, _, _ := strings.Cut(entry, "=")
		names = append(names, name)
	}
	return names
}

// ProxyEnv is every variable the stack's proxy file sets, as NAME=value in its order, the variables that point a
// job's tools at the proxy its container carries to the host.
func ProxyEnv() []string {
	return assigned(proxyFile)
}

// assigned lists every assignment of a file of the stack as NAME=value, past comments and blank lines, in its order.
func assigned(file string) []string {
	data, _ := fs.ReadFile(files, path.Join(source, file))
	var out []string
	// Take every line that assigns a variable
	for line := range strings.Lines(string(data)) {
		entry := strings.TrimSpace(line)
		name, _, ok := strings.Cut(entry, "=")
		// Take a line that assigns a variable
		if ok && !strings.HasPrefix(name, "#") {
			out = append(out, entry)
		}
	}
	return out
}

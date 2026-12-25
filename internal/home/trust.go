package home

import (
	"io/fs"
	"path"
	"strings"
)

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

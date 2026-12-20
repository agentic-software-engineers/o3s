package vm

import (
	"bufio"
	_ "embed"
	"strings"
)

// versionsEnv holds the pinned releases every home's VM is built from, one NAME=value per line.
//
//go:embed versions.env
var versionsEnv string

// Versions reads the pinned releases, one NAME=value per line, past comments and blank lines.
func Versions() map[string]string {
	v := map[string]string{}
	s := bufio.NewScanner(strings.NewReader(versionsEnv))
	// Take every line that names a release
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		name, value, ok := strings.Cut(line, "=")
		// Keep the lines that name a release
		if ok && !strings.HasPrefix(line, "#") {
			v[name] = value
		}
	}
	return v
}

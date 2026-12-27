package broker

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
)

// Where the bridge keeps the credentials of the tools that read them from a file.
const (
	// Dir is the cage's folder for the credentials the bridge keeps and docker's config.
	Dir = "/etc/o3s"
	// NpmrcFile is npm's config in Dir, which npm reads as its global config.
	NpmrcFile = "npmrc"
	// NetrcFile is pip's netrc in Dir.
	NetrcFile = "netrc"
)

// Keep writes npm's config and pip's netrc into a folder from the broker the load hands back, at once and at every
// tick until the context ends, rewriting a file whenever what it holds changes, whether the allowlist changed or a
// binding ended. A load that fails leaves the files as they were and goes to the report, once until the next success.
func Keep(ctx context.Context, dir string, every time.Duration, load func() (Broker, error), report func(error)) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	var failed string
	// Write the files on every tick until the context ends
	for {
		err := write(dir, load)
		// Report a failure once until the files write again
		if err != nil && err.Error() != failed {
			report(err)
		}
		failed = ""
		// Note the failure the report last carried
		if err != nil {
			failed = err.Error()
		}
		// Stop once the context ends, and wait for the next tick otherwise
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// write writes each file from the broker the load hands back, where what it holds changed.
func write(dir string, load func() (Broker, error)) error {
	b, err := load()
	// Hand back an allowlist that fails to read
	if err != nil {
		return err
	}
	// Hand back a folder that fails to form
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // every user's tools read the folder
		return err
	}
	// Write each file whose content changed
	for name, data := range map[string][]byte{NpmrcFile: b.Npmrc(), NetrcFile: b.Netrc()} {
		path := filepath.Join(dir, name)
		// Leave a file that already holds its content
		if held, err := os.ReadFile(path); err == nil && bytes.Equal(held, data) {
			continue
		}
		// Hand back a file that fails to land
		if err := atomicfile.Write(path, data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

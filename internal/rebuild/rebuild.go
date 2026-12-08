// Package rebuild rebuilds an o3s home's cage with the devcontainer CLI, the way the editor's rebuild does.
package rebuild

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/agentic-software-engineers/o3s/internal/paths"
)

// CLI finds o3s's own devcontainer CLI, or one on PATH, and reports whether the host holds one.
func CLI() (string, bool) {
	installed := filepath.Join(paths.Devcontainers(), "bin", "devcontainer")
	// Take the CLI o3s installed
	if info, err := os.Stat(installed); err == nil && info.Mode()&0o111 != 0 {
		return installed, true
	}
	path, err := exec.LookPath("devcontainer")
	return path, err == nil
}

// Run rebuilds the cage of a home, passing the CLI's log and its result on.
func Run(ctx context.Context, cli, home string, out io.Writer) error {
	result, err := Up(ctx, cli, home, out, "--remove-existing-container")
	_, _ = out.Write(result)
	return err
}

// Up raises the cage of a home with the devcontainer CLI and hands back the result it prints. The CLI keeps the output
// of the commands it runs in its log when the log comes as JSON records, Compose's own error among them, so it writes
// that log, which reaches log as the CLI's plain log reads.
func Up(ctx context.Context, cli, home string, log io.Writer, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, cli, append([]string{"up", "--workspace-folder", home, "--log-format", "json"}, args...)...) //nolint:gosec // o3s runs the devcontainer CLI it found, with the arguments it builds itself
	var out bytes.Buffer
	plain := &events{out: log}
	cmd.Stdout, cmd.Stderr = &out, plain
	err := cmd.Run()
	plain.flush()
	return out.Bytes(), err
}

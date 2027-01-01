// Package rebuild rebuilds an o3s home's cage with the devcontainer CLI, the way the editor's rebuild does.
package rebuild

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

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

// merged is the part of devcontainer read-configuration's result that names the VS Code extensions: one list for
// each source of the merged configuration, the home's devcontainer.json and its features among them.
type merged struct {
	MergedConfiguration struct {
		Customizations struct {
			VSCode []struct {
				Extensions []string `json:"extensions"`
			} `json:"vscode"`
		} `json:"customizations"`
	} `json:"mergedConfiguration"`
}

// Extensions reads the VS Code extensions the merged configuration of the home's running cage names, in the order its
// sources name them, each once. An extension a source names with a leading minus leaves the list, as the dev container
// specification reads it.
func Extensions(ctx context.Context, cli, home string) ([]string, error) {
	out, err := exec.CommandContext(ctx, cli, "read-configuration", "--workspace-folder", home, "--include-merged-configuration", "--log-format", "json").Output() //nolint:gosec // o3s runs the devcontainer CLI it found, with the arguments it builds itself
	// Hand back a configuration that stays unread
	if err != nil {
		return nil, fmt.Errorf("read the cage's configuration: %w", err)
	}
	var m merged
	// Hand back a result in another shape
	if err := json.Unmarshal(out, &m); err != nil {
		return nil, fmt.Errorf("read the cage's configuration: %w", err)
	}
	var list []string
	// Take every source's extensions in turn
	for _, source := range m.MergedConfiguration.Customizations.VSCode {
		// Add each extension once, and take out one a source names with a minus
		for _, id := range source.Extensions {
			name, left := strings.CutPrefix(id, "-")
			list = slices.DeleteFunc(list, func(kept string) bool {
				return strings.EqualFold(strings.SplitN(kept, "@", 2)[0], strings.SplitN(name, "@", 2)[0])
			})
			// Keep an extension the source adds
			if !left {
				list = append(list, id)
			}
		}
	}
	return list, nil
}

package host

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// StackOwner names the home whose stack holds the name on this machine's Docker, and empty where no stack holds it.
func StackOwner(ctx context.Context, name string) (string, error) {
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "docker", "compose", "ls", "--all", "--format", "json")
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	// Name a daemon out of reach
	if err != nil {
		return "", fmt.Errorf("ask Docker for its stacks: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	var stacks []struct {
		Name        string
		ConfigFiles string
	}
	// Hand back an answer in another shape
	if err := json.Unmarshal(bytes.TrimSpace(out), &stacks); err != nil {
		return "", fmt.Errorf("read Docker's stacks %q: %w", strings.TrimSpace(string(out)), err)
	}
	// Find the stack of that name, whose first compose file sits in its home's .devcontainer folder
	for _, s := range stacks {
		// Take the stack of that name
		if s.Name == name {
			first, _, _ := strings.Cut(s.ConfigFiles, ",")
			return filepath.Dir(filepath.Dir(first)), nil
		}
	}
	return "", nil
}

package host

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// DefaultStack is the name a home's stack takes unless the home names its own.
const DefaultStack = "o3s"

// stackName is the shape compose takes for a project's name.
var stackName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// ValidStack reports whether a name fits the rules compose takes for a project's name.
func ValidStack(name string) bool {
	return stackName.MatchString(name)
}

// Stack reads the name a home's stack holds, and empty for a home that names none yet.
func Stack(home string) string {
	return valueIn(envFile(home), "O3S_STACK")
}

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
		if s.Name == name {
			first, _, _ := strings.Cut(s.ConfigFiles, ",")
			return filepath.Dir(filepath.Dir(first)), nil
		}
	}
	return "", nil
}

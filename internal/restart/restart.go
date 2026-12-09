// Package restart finds the containers an o3s home runs, and stops or removes them.
package restart

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// Containers lists the running containers of one service of the home's stack.
//
// The engine's list can trail a stop by a moment, so it names the candidates and each container's own state, which the
// engine reads under the container's lock, decides which of them run.
func Containers(ctx context.Context, home, service string) ([]string, error) {
	out, err := docker(ctx, "ps", "-aq", "--filter", Stack(home), "--filter", "label=com.docker.compose.service="+service)
	ids := strings.Fields(out)
	// Hand back an engine that fails to answer, or a service free of containers
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	out, err = docker(ctx, append([]string{"inspect", "--format", "{{.State.Running}}"}, ids...)...)
	// Hand back states that stay unread
	if err != nil {
		return nil, err
	}
	states := strings.Fields(out)
	var running []string
	// Keep every container whose own state says it runs
	for i, id := range ids {
		// Keep a container the engine reports running
		if i < len(states) && states[i] == "true" {
			running = append(running, id)
		}
	}
	return running, nil
}

// Container is one container of a service of the home's stack: its ID, whether it runs, and the value of one of its
// labels.
type Container struct {
	ID      string
	Running bool
	Label   string
}

// Labeled lists every container of one service of the home's stack, running or stopped, with the value of one label,
// empty where a container lacks it.
func Labeled(ctx context.Context, home, service, label string) ([]Container, error) {
	out, err := docker(ctx, "ps", "-aq", "--filter", Stack(home), "--filter", "label=com.docker.compose.service="+service)
	ids := strings.Fields(out)
	// Hand back an engine that fails to answer, or a service free of containers
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	out, err = docker(ctx, append([]string{"inspect", "--format", fmt.Sprintf("{{.State.Running}} {{index .Config.Labels %q}}", label)}, ids...)...)
	// Hand back containers that stay unread
	if err != nil {
		return nil, err
	}
	var containers []Container
	// Read every container's state and label, one line each in the order of the IDs
	for i, line := range slices.Collect(strings.Lines(out)) {
		// Leave a line beyond the containers asked for
		if i >= len(ids) {
			break
		}
		state, value, _ := strings.Cut(strings.TrimSpace(line), " ")
		containers = append(containers, Container{ID: ids[i], Running: state == "true", Label: value})
	}
	return containers, nil
}

// RemoveContainer removes one stopped container of the home's stack, its volumes kept.
func RemoveContainer(ctx context.Context, id string) error {
	_, err := docker(ctx, "rm", id)
	return err
}

// Stack is the engine's filter for the containers of the home's stack, by the folder Compose read the stack from.
func Stack(home string) string {
	return "label=com.docker.compose.project.working_dir=" + filepath.Join(home, ".devcontainer")
}

// All lists every container of the home's stack, running or stopped.
func All(ctx context.Context, home string) ([]string, error) {
	out, err := docker(ctx, "ps", "-aq", "--filter", Stack(home))
	return strings.Fields(out), err
}

// Stop stops every container of the home's stack, and reports how many it stopped.
func Stop(ctx context.Context, home string) (int, error) {
	return each(ctx, home, "stop")
}

// Remove removes every container of the home's stack, its files and volumes kept, and reports how many it removed.
func Remove(ctx context.Context, home string) (int, error) {
	return each(ctx, home, "rm", "--force")
}

// each runs one engine command on every container of the home's stack, running or stopped, and reports how many it
// reached.
func each(ctx context.Context, home string, verb ...string) (int, error) {
	ids, err := All(ctx, home)
	// Hand back an engine that fails to answer
	if err != nil {
		return 0, err
	}
	// Leave a home free of containers as it is
	if len(ids) == 0 {
		return 0, nil
	}
	_, err = docker(ctx, append(verb, ids...)...)
	return len(ids), err
}

// docker runs the container engine's CLI and hands back what it printed.
func docker(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	// Hand back the engine's own output along with the failure
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("docker %s: %w\n%s", strings.Join(args, " "), err, stderr.String())
	}
	return stdout.String(), nil
}

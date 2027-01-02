// Package restart finds the containers an o3s home runs, reads how they ended, and stops or removes them.
package restart

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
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

// OOMKilled names a container the kernel's out-of-memory killer ended, as the container engine's state names it.
const OOMKilled = "OOMKilled"

// State is the part of a container's state the engine reports that tells how it ended.
type State struct {
	// OOMKilled reports a container the kernel's out-of-memory killer ended.
	OOMKilled bool `json:"OOMKilled"`
	// ExitCode is the code the container's process ended with.
	ExitCode int `json:"ExitCode"`
	// Pid is the container's first process as this system sees it, zero while the container stands still.
	Pid int `json:"Pid"`
}

// Reason names why a container ended where its state tells, OOMKilled for one the out-of-memory killer ended, and
// empty for an ordinary end.
func (s State) Reason() string {
	// Name the out-of-memory killer's end
	if s.OOMKilled {
		return OOMKilled
	}
	return ""
}

// Ended names why the last container of one service of the home's stack ended, empty where it ended in the ordinary
// way or the service has yet to end.
func Ended(ctx context.Context, home, service string) (string, error) {
	out, err := docker(ctx, "ps", "-aq", "--latest", "--filter", Stack(home), "--filter", "label=com.docker.compose.service="+service, "--filter", "status=exited")
	id := strings.TrimSpace(out)
	// Hand back an engine that fails to answer, or a service that has yet to end
	if err != nil || id == "" {
		return "", err
	}
	s, err := Inspect(ctx, id)
	return s.Reason(), err
}

// Inspect reads a container's state.
func Inspect(ctx context.Context, id string) (State, error) {
	out, err := docker(ctx, "inspect", "--format", "{{json .State}}", id)
	// Hand back a state that stays unread
	if err != nil {
		return State{}, err
	}
	var s State
	// Hand back a state that fails to parse
	if err := json.Unmarshal([]byte(out), &s); err != nil {
		return State{}, fmt.Errorf("docker inspect %s: %w", id, err)
	}
	return s, nil
}

// Start is when a running container started and the runtime it runs under, as the container engine names them.
type Start struct {
	At      time.Time
	Runtime string
}

// Started reads when a container started and the runtime it runs under.
func Started(ctx context.Context, id string) (Start, error) {
	out, err := docker(ctx, "inspect", "--format", "{{.State.StartedAt}} {{.HostConfig.Runtime}}", id)
	// Hand back a start that stays unread
	if err != nil {
		return Start{}, err
	}
	at, runtime, _ := strings.Cut(strings.TrimSpace(out), " ")
	started, err := time.Parse(time.RFC3339Nano, at)
	// Hand back a start in another form
	if err != nil {
		return Start{}, fmt.Errorf("docker inspect %s: %w", id, err)
	}
	return Start{At: started, Runtime: runtime}, nil
}

// StopContainer stops one container of the home's stack.
func StopContainer(ctx context.Context, id string) error {
	_, err := docker(ctx, "stop", id)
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

// The labels of the stack's volumes that go with its containers: the ones that hold the tools its services hand the
// cage, and the one that holds the cage's SSH host key, which a recreated cage keeps and a removed one takes along.
const (
	ToolLabel    = "io.o3s.tool"
	HostKeyLabel = "io.o3s.host-key"
)

// Remove removes every container of the home's stack with the volumes of the tools they were handed and the cage's SSH
// host key, keeps its files and its other volumes, and reports how many containers it removed.
func Remove(ctx context.Context, home string) (int, error) {
	ids, err := All(ctx, home)
	// Hand back an engine that fails to answer
	if err != nil {
		return 0, err
	}
	// Leave a home free of containers as it is
	if len(ids) == 0 {
		return 0, nil
	}
	out, err := docker(ctx, append([]string{"inspect", "--format", `{{index .Config.Labels "com.docker.compose.project"}}`}, ids...)...)
	// Hand back containers whose stack stays unknown
	if err != nil {
		return 0, err
	}
	// Hand back containers that stay
	if _, err := docker(ctx, append([]string{"rm", "--force"}, ids...)...); err != nil {
		return 0, err
	}
	var volumes []string
	// Gather the volumes that go with the containers, of each stack they belonged to
	for _, project := range slices.Compact(slices.Sorted(slices.Values(strings.Fields(out)))) {
		// Gather the volumes under each label that lets them go
		for _, label := range []string{ToolLabel, HostKeyLabel} {
			listed, err := docker(ctx, "volume", "ls", "-q", "--filter", "label="+label, "--filter", "label=com.docker.compose.project="+project)
			// Hand back an engine that fails to list the volumes
			if err != nil {
				return len(ids), err
			}
			volumes = append(volumes, strings.Fields(listed)...)
		}
	}
	// Remove the volumes that go, where the stack holds any
	if len(volumes) > 0 {
		_, err = docker(ctx, append([]string{"volume", "rm"}, volumes...)...)
	}
	return len(ids), err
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

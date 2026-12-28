package ide

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path"
	"strings"
)

// cageService is the service the stack runs the cage as.
const cageService = "cage"

// attachConfig is the container a VS Code window attaches to, as the Dev Containers extension names it in the
// address of an attached container: the container by its name, and the Docker context that reaches its engine.
type attachConfig struct {
	ContainerName string         `json:"containerName"`
	Settings      attachSettings `json:"settings"`
}

// attachSettings names the Docker context the extension runs Docker's CLI with.
type attachSettings struct {
	Context string `json:"context"`
}

// AttachURI is the address VS Code opens a running cage at through the host a Remote-SSH window connected with: the
// container and the Docker context that reaches it in hex, the host, and the workspace inside the cage.
func AttachURI(container, dockerContext, sshHost, workspace string) string {
	config, _ := json.Marshal(attachConfig{ContainerName: "/" + container, Settings: attachSettings{Context: dockerContext}})
	authority := "attached-container+" + hex.EncodeToString(config) + "@ssh-remote+" + sshHost
	return "vscode-remote://" + authority + path.Join(workspaceFolder, workspace)
}

// vmEndpoint is the engine of a VM as Docker reaches it, over the SSH entry o3s writes for the VM.
func vmEndpoint(vm string) string {
	return "ssh://" + vm
}

// contextEndpoint reads where the Docker context of the given name reaches, and reports a context that stands.
func contextEndpoint(ctx context.Context, name string) (string, bool) {
	out, err := exec.CommandContext(ctx, "docker", "context", "inspect", name, "--format", "{{.Endpoints.docker.Host}}").Output()
	return strings.TrimSpace(string(out)), err == nil
}

// DockerContext makes the Docker context of the VM's name, which reaches the VM's engine over the VM's SSH entry, keeps
// the one that reaches it already, and names a context of that name that reaches elsewhere.
func DockerContext(ctx context.Context, vm string) error {
	endpoint, ok := contextEndpoint(ctx, vm)
	// Keep the context that reaches the VM already
	if ok && endpoint == vmEndpoint(vm) {
		return nil
	}
	// Leave a context of the VM's name that reaches elsewhere as it is
	if ok {
		return fmt.Errorf("the Docker context %s reaches %s, remove it with docker context rm %s so o3s cage ide reaches the VM %s", vm, endpoint, vm, vm)
	}
	out, err := exec.CommandContext(ctx, "docker", "context", "create", vm, "--description", "the engine of the o3s VM "+vm,
		"--docker", "host="+vmEndpoint(vm)).CombinedOutput()
	// Hand back a context that stays unmade, in Docker's words
	if err != nil {
		return fmt.Errorf("make the Docker context %s: %w: %s", vm, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// RemoveDockerContext removes the Docker context of the VM's name where it reaches the VM, and leaves every other one.
func RemoveDockerContext(ctx context.Context, vm string) error {
	// Pass on a machine without Docker's CLI, which holds no context
	if _, err := exec.LookPath("docker"); err != nil {
		return nil
	}
	endpoint, ok := contextEndpoint(ctx, vm)
	// Leave a missing context and one that reaches elsewhere
	if !ok || endpoint != vmEndpoint(vm) {
		return nil
	}
	out, err := exec.CommandContext(ctx, "docker", "context", "rm", "--force", vm).CombinedOutput()
	// Hand back a context that stays, in Docker's words
	if err != nil {
		return fmt.Errorf("remove the Docker context %s: %w: %s", vm, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// RunningCage finds the running cage of the stack in the VM, whose Compose files sit in the given folder, through
// the VM's Docker context, and names the start where none runs.
func RunningCage(ctx context.Context, vm, composeDir string) (string, error) {
	out, err := exec.CommandContext(ctx, "docker", "--context", vm, "ps",
		"--filter", "label=com.docker.compose.project.working_dir="+composeDir,
		"--filter", "label=com.docker.compose.service="+cageService, "--format", "{{.Names}}").Output()
	// Hand back an engine that stays out of reach, in Docker's words
	if err != nil {
		// Take Docker's own words where it gives them
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			return "", fmt.Errorf("reach the engine of the VM %s: %w: %s", vm, err, strings.TrimSpace(string(exit.Stderr)))
		}
		return "", fmt.Errorf("reach the engine of the VM %s: %w", vm, err)
	}
	names := strings.Fields(string(out))
	// Point a cage that runs nowhere at its start
	if len(names) == 0 {
		return "", fmt.Errorf("the cage in the VM %s is stopped, start it with o3s cage start", vm)
	}
	return names[0], nil
}

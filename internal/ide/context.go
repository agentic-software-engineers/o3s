package ide

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// vmEndpoint is the engine of a VM as Docker reaches it, over the SSH entry o3s writes for the VM.
func vmEndpoint(vm string) string {
	return "ssh://" + vm
}

// RemoveDockerContext removes what releases up to 0.9.3 made for a VS Code Remote-SSH window: the Docker context of
// the VM's name that reaches the VM's engine over the VM's SSH entry. It leaves every other context, and passes on a
// machine without Docker's CLI or without that context.
func RemoveDockerContext(ctx context.Context, vm string) error {
	// Pass on a machine without Docker's CLI, which holds no context
	if _, err := exec.LookPath("docker"); err != nil {
		return nil
	}
	out, err := exec.CommandContext(ctx, "docker", "context", "inspect", vm, "--format", "{{.Endpoints.docker.Host}}").Output()
	// Leave a missing context and one that reaches elsewhere
	if err != nil || strings.TrimSpace(string(out)) != vmEndpoint(vm) {
		return nil
	}
	out, err = exec.CommandContext(ctx, "docker", "context", "rm", "--force", vm).CombinedOutput()
	// Hand back a context that stays, in Docker's words
	if err != nil {
		return fmt.Errorf("remove the Docker context %s: %w: %s", vm, err, strings.TrimSpace(string(out)))
	}
	return nil
}

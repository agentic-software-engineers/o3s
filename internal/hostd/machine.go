package hostd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/access"
	"github.com/agentic-software-engineers/o3s/internal/job"
	"github.com/agentic-software-engineers/o3s/internal/paths"
)

// mount is one of the cage container's mounts, as the engine's inspect names it.
type mount struct {
	Type   string
	Name   string
	Source string
	RW     bool
}

// fromMachine lists what this machine hands the home's cage: the running cage's mounts from the engine, each read-only
// or read-write. The editor's connection adds nothing to them, as the cage's sshd refuses the SSH agent
// (images/cage/sshd.conf) and git in the cage asks o3s's credential helper, not the editor's sign-in
// (internal/home/stack/cage/vscode-settings.sh). A stopped cage holds no mounts, and an engine that gives no answer or
// names the mounts in another shape fails, leaving the list unknown.
func fromMachine(ctx context.Context, t job.Transport, p Place) ([]access.Forward, error) {
	line, err := cage(ctx, t, p, "{{.State}} {{.ID}}")
	// Hand back an engine that gives no answer, and take a home without a cage as holding no mounts
	switch {
	case errors.Is(err, errNoCage):
		return []access.Forward{}, nil
	case err != nil:
		return nil, err
	}
	state, id, _ := strings.Cut(strings.TrimSpace(line), " ")
	// List nothing for a cage that stands stopped
	if state != "running" {
		return []access.Forward{}, nil
	}
	return mountsOf(ctx, t, id)
}

// mountsOf reads the container's mounts from the engine: a folder of this machine by its path, shortened the way a
// shell shows it, and a volume by its name in the stack.
func mountsOf(ctx context.Context, t job.Transport, id string) ([]access.Forward, error) {
	var out strings.Builder
	format := `{{index .Config.Labels "com.docker.compose.project"}} {{json .Mounts}}`
	// Hand back an engine that gives no answer
	if err := t.Docker(ctx, []string{"inspect", "--format", format, id}, nil, &out, io.Discard); err != nil {
		return nil, err
	}
	project, list, _ := strings.Cut(strings.TrimSpace(out.String()), " ")
	var mounts []mount
	// Hand back mounts named in another shape
	if err := json.Unmarshal([]byte(list), &mounts); err != nil {
		return nil, fmt.Errorf("the cage's mounts: %w", err)
	}
	forwards := make([]access.Forward, 0, len(mounts))
	// Name each mount by where it comes from and how the cage holds it
	for _, m := range mounts {
		what := paths.Short(m.Source)
		// Name a volume by its name in the stack
		if m.Type == "volume" {
			what = strings.TrimPrefix(m.Name, project+"_")
		}
		mode := access.ReadOnly
		// Mark a mount the cage writes to
		if m.RW {
			mode = access.ReadWrite
		}
		forwards = append(forwards, access.Forward{What: what, Mode: mode, Via: access.Engine})
	}
	return forwards, nil
}

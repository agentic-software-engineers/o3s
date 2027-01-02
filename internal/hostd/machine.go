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

// How this machine hands the cage each thing.
const (
	// ModeReadOnly is a mount the cage reads alone.
	ModeReadOnly = "read-only"
	// ModeReadWrite is a mount the cage reads and writes.
	ModeReadWrite = "read-write"
	// ModeRefused is what the editor's connection asks to carry and the cage's sshd refuses.
	ModeRefused = "refused"
	// ModeKeptOut is what the editor could carry and o3s's way of attaching it keeps out.
	ModeKeptOut = "kept out"
)

// The ways each thing reaches the cage.
const (
	// ViaEngine is the engine's mounts of the cage container.
	ViaEngine = "engine"
	// ViaEditor is the editor's connection, VS Code over the cage's own SSH.
	ViaEditor = "VS Code over SSH"
)

// editorForwards are what the editor's connection carries by the way o3s attaches it: the cage's sshd refuses the SSH
// agent (images/cage/sshd.conf), and git in the cage asks o3s's credential helper, not the editor's sign-in
// (internal/home/stack/cage/vscode-settings.sh), in a VS Code instance of o3s's own that holds no sign-in.
var editorForwards = []access.Forward{
	{What: "SSH agent", Mode: ModeRefused, Via: ViaEditor},
	{What: "git credentials", Mode: ModeKeptOut, Via: ViaEditor},
}

// mount is one of the cage container's mounts, as the engine's inspect names it.
type mount struct {
	Type   string
	Name   string
	Source string
	RW     bool
}

// fromMachine lists what this machine hands the home's cage: the running cage's mounts from the engine, each read-only
// or read-write, and after them what the editor's connection carries. A stopped cage holds no mounts, and an engine
// that gives no answer or names the mounts in another shape fails, leaving the list unknown.
func fromMachine(ctx context.Context, t job.Transport, p Place) ([]access.Forward, error) {
	line, err := cage(ctx, t, p, "{{.State}} {{.ID}}")
	// Hand back an engine that gives no answer, and take a home without a cage as holding no mounts
	switch {
	case errors.Is(err, errNoCage):
		return editorForwards, nil
	case err != nil:
		return nil, err
	}
	state, id, _ := strings.Cut(strings.TrimSpace(line), " ")
	// List the editor alone for a cage that stands stopped
	if state != "running" {
		return editorForwards, nil
	}
	mounts, err := mountsOf(ctx, t, id)
	// Hand back mounts that stay unread
	if err != nil {
		return nil, err
	}
	return append(mounts, editorForwards...), nil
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
		mode := ModeReadOnly
		// Mark a mount the cage writes to
		if m.RW {
			mode = ModeReadWrite
		}
		forwards = append(forwards, access.Forward{What: what, Mode: mode, Via: ViaEngine})
	}
	return forwards, nil
}

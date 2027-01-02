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

// The ways something reaches the cage besides the engine's mounts of this machine's folders.
const (
	// editor is the editor o3s attaches to the cage, by its name.
	editor = "VS Code"
	// viaVM is the VM a home in its VM runs its cage in, whose own folders its cage mounts.
	viaVM = "VM"
)

// cageUser is the user the cage's tools and the editor's server run as, as the stack names it.
const cageUser = "ubuntu"

// noSSHD is what the read of the cage's sshd writes for a cage without one, which the editor reaches the way older
// builds attached it, forwarding the agent and the editor's git credentials.
const noSSHD = "no sshd"

// sshdRead writes the settings the cage's sshd runs with: its own account of them, and its configuration files in the
// order it reads them where it gives none, as before it made its host keys.
const sshdRead = `command -v sshd > /dev/null 2>&1 || { echo '` + noSSHD + `'; exit 0; }
sshd -T 2> /dev/null || cat /etc/ssh/sshd_config.d/*.conf /etc/ssh/sshd_config 2> /dev/null || true`

// gitHelpers is the line the read of the cage's git writes between the editor server's settings and git's helpers.
const gitHelpers = "-- git helpers --"

// gitRead writes the settings of the editor's server in the cage, and then every credential helper git names.
const gitRead = `cat "$HOME/.vscode-server/data/Machine/settings.json" 2> /dev/null
echo
echo '` + gitHelpers + `'
git config --get-all credential.helper 2> /dev/null || true`

// mount is one of the cage container's mounts, as the engine's inspect names it.
type mount struct {
	Type   string
	Name   string
	Source string
	RW     bool
}

// fromMachine lists what reaches the home's running cage: its mounts from the engine, each read-only or read-write,
// and what the editor's connection carries, as the cage's sshd and git say it stands. The cage's sshd is the barrier
// to read, as the editor may ask for the agent past the entry's ForwardAgent no; its answer is the cage's own word,
// which a cage whose root is already taken could bend. A stopped cage holds nothing,
// and an engine that gives no answer or answers in another shape fails, leaving the list unknown.
func fromMachine(ctx context.Context, engine job.Transport, p Place) ([]access.Forward, error) {
	line, err := cage(ctx, engine, p, "{{.State}} {{.ID}}")
	// Hand back an engine that gives no answer, and take a home without a cage as holding nothing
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
	mounts, err := mountsOf(ctx, engine, id, p.Transport != nil)
	// Hand back mounts that stay unread
	if err != nil {
		return nil, err
	}
	connection, err := editorOf(ctx, engine, id)
	// Hand back an editor's connection that stays unread
	if err != nil {
		return nil, err
	}
	return append(mounts, connection...), nil
}

// mountsOf reads the container's mounts from the engine: a folder by its path, a volume by its name in the stack and
// any other mount by its type. A home in its VM mounts the VM's folders, which list by their paths there through the
// VM, and a home on this machine mounts this machine's, shortened the way a shell shows them.
func mountsOf(ctx context.Context, engine job.Transport, id string, inVM bool) ([]access.Forward, error) {
	var out strings.Builder
	format := `{{index .Config.Labels "com.docker.compose.project"}} {{json .Mounts}}`
	// Hand back an engine that gives no answer
	if err := engine.Docker(ctx, []string{"inspect", "--format", format, id}, nil, &out, io.Discard); err != nil {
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
		f := access.Forward{What: paths.Short(m.Source), Mode: access.ReadOnly, Via: access.Engine}
		// Name a volume by its name in the stack, a mount without a source by its type, and a VM's folder as the VM's
		switch {
		case m.Type == "volume":
			f.What = strings.TrimPrefix(m.Name, project+"_")
		case m.Source == "":
			f.What = m.Type
		case inVM:
			f.What, f.Via = m.Source, viaVM
		}
		// Mark a mount the cage writes to
		if m.RW {
			f.Mode = access.ReadWrite
		}
		forwards = append(forwards, f)
	}
	return forwards, nil
}

// editorOf reads what the editor's connection carries into the running cage: the SSH agent and its sockets where the
// cage's sshd forwards either, or where the cage runs none and the editor attaches the way older builds did, and git
// credentials where git may still ask the editor.
func editorOf(ctx context.Context, engine job.Transport, id string) ([]access.Forward, error) {
	sshd, err := inCage(ctx, engine, id, "root", sshdRead)
	// Hand back a cage whose sshd stays unread
	if err != nil {
		return nil, err
	}
	git, err := inCage(ctx, engine, id, cageUser, gitRead)
	// Hand back a cage whose git stays unread
	if err != nil {
		return nil, err
	}
	agent := access.Forward{What: "SSH agent", Mode: access.Refused, Via: editor}
	// Mark the agent forwarded where the cage's sshd forwards it or its sockets, or runs nowhere
	if strings.TrimSpace(sshd) == noSSHD || forwards(sshd, "allowagentforwarding") || forwards(sshd, "allowstreamlocalforwarding") {
		agent.Mode = access.Forwarded
	}
	credentials := access.Forward{What: "git credentials", Mode: access.KeptOut, Via: editor}
	// Mark git credentials forwarded where git may still ask the editor
	if strings.TrimSpace(sshd) == noSSHD || asksEditor(git) {
		credentials.Mode = access.Forwarded
	}
	return []access.Forward{agent, credentials}, nil
}

// inCage runs the script in the running cage as the user, and hands back what it writes.
func inCage(ctx context.Context, engine job.Transport, id, user, script string) (string, error) {
	var out strings.Builder
	// Hand back an engine that fails to run the script
	if err := engine.Docker(ctx, []string{"exec", "-u", user, id, "sh", "-c", script}, nil, &out, io.Discard); err != nil {
		return "", err
	}
	return out.String(), nil
}

// forwards reports whether sshd's settings let the setting forward: its first value in them, sshd taking the first of
// each and reading up to its first Match block alike for every connection, is anything but no, and absent is sshd's
// default, yes.
func forwards(settings, setting string) bool {
	// Take the first value the settings give, up to the first Match block
	for line := range strings.Lines(settings) {
		fields := strings.Fields(line)
		// Stop at the settings that apply to some connections alone
		if len(fields) > 0 && strings.EqualFold(fields[0], "match") {
			break
		}
		// Take the setting's first value
		if len(fields) > 1 && strings.EqualFold(fields[0], setting) {
			return !strings.EqualFold(fields[1], "no")
		}
	}
	return true
}

// asksEditor reports whether git in the cage may ask the editor for credentials: the editor server's settings leave its
// GitHub or terminal authentication on, as they do unless both are false, or git names a helper of the editor's.
func asksEditor(git string) bool {
	settings, helpers, _ := strings.Cut(git, gitHelpers)
	var s map[string]any
	// Take settings that fail to read, or leave either authentication on, as asking the editor
	if json.Unmarshal([]byte(settings), &s) != nil || s["github.gitAuthentication"] != false || s["git.terminalAuthentication"] != false {
		return true
	}
	return strings.Contains(strings.ToLower(helpers), "vscode")
}

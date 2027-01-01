package ide

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"path"
	"path/filepath"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/paths"
)

// RemoteSSH is the extension VS Code reaches a cage with over its SSH entry.
const RemoteSSH = "ms-vscode-remote.remote-ssh"

// Instance is the VS Code instance o3s opens cages in, apart from the user's own VS Code. Its settings, its sign-ins,
// its extensions and the data VS Code shares between its instances sit in a folder of its own, so none of the user's
// sign-ins reaches a cage, and the theme and extensions the user sets up in it serve every cage.
type Instance struct {
	// Dir is the instance's folder as VS Code names it, with forward slashes.
	Dir string
}

// Args are the words that run the VS Code CLI in the instance, followed by the words given.
func (i Instance) Args(words ...string) []string {
	return append([]string{
		"--user-data-dir", i.Dir + "/data",
		"--extensions-dir", i.Dir + "/extensions",
		"--shared-data-dir", i.Dir + "/shared",
	}, words...)
}

// Open opens the address in the instance with the VS Code CLI code, once Remote-SSH, which reaches the cage, is in it.
func (i Instance) Open(ctx context.Context, uri string) error {
	list, err := i.code(ctx, "--list-extensions").Output()
	// Hand back an instance whose extensions stay unknown
	if err != nil {
		return err
	}
	// Install Remote-SSH where the instance lacks it
	if !listed(list, RemoteSSH) {
		// Hand back an instance that stays without Remote-SSH
		if out, err := i.code(ctx, "--install-extension", RemoteSSH).CombinedOutput(); err != nil {
			return errors.New("install Remote-SSH in o3s's VS Code: " + strings.TrimSpace(string(out)))
		}
	}
	return i.code(ctx, "--file-uri", uri).Run()
}

// code is the VS Code CLI run in the instance with the words given.
func (i Instance) code(ctx context.Context, words ...string) *exec.Cmd {
	return exec.CommandContext(ctx, "code", i.Args(words...)...) //nolint:gosec // o3s runs the VS Code CLI with its own instance's folders and the address it builds from the home's own names
}

// listed reports whether the extension list the VS Code CLI printed names the extension, which it may print in another
// case.
func listed(list []byte, extension string) bool {
	// Look through each extension the list names
	for line := range bytes.SplitSeq(list, []byte("\n")) {
		// Take the extension the list names in any case
		if strings.EqualFold(strings.TrimSpace(string(line)), extension) {
			return true
		}
	}
	return false
}

// Instance is o3s's VS Code instance on this machine, in the folder o3s keeps its data in.
func (linux) Instance(context.Context) (Instance, error) {
	return Instance{Dir: filepath.ToSlash(filepath.Join(paths.Data(), "vscode"))}, nil
}

// Instance names the commands o3s prints instead, since the VS Code instance sits on the machine the session comes
// from, which o3s writes nothing on.
func (remote) Instance(context.Context) (Instance, error) {
	return Instance{}, errors.New("VS Code over SSH opens the cage in the instance the commands o3s cage ide prints open")
}

// Instance is o3s's VS Code instance on the Windows side, in the Windows local app data, where the VS Code beside WSL
// keeps it.
func (wsl) Instance(ctx context.Context) (Instance, error) {
	appData, err := windowsFolder(ctx, "LOCALAPPDATA")
	// Hand back a Windows folder that stays unknown
	if err != nil {
		return Instance{}, err
	}
	return Instance{Dir: path.Join(strings.ReplaceAll(appData, `\`, "/"), "o3s", "vscode")}, nil
}

package hostd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/access"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/job"
	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// cageEngine stands in for the Docker the home's cage runs on: it answers the search for the cage with its state and
// ID, the inspect of the cage with its Compose project and mounts, and the reads in the cage with what its sshd and
// its git name.
type cageEngine struct {
	state  string
	mounts string
	// sshd is what the read of the cage's sshd writes, as root.
	sshd string
	// git is what the read of the cage's git writes, as the cage's user.
	git string
	// down fails every call, and execDown the reads in the cage alone.
	down, execDown bool
}

// Docker answers each call with its line, and fails the way a silent engine does where it is down.
func (e cageEngine) Docker(_ context.Context, args []string, _ io.Reader, out, _ io.Writer) error {
	// Fail as an engine that gives no answer
	if e.down || (e.execDown && args[0] == "exec") {
		return errors.New("Cannot connect to the Docker daemon")
	}
	// Answer the search, the inspect and each read in the cage
	switch {
	case args[0] == "ps":
		fmt.Fprintf(out, "%s %s\n", e.state, fixture.CageContainer)
	case args[0] == "inspect":
		fmt.Fprintf(out, "%s %s\n", fixture.VMName, e.mounts)
	case slices.Contains(args, "root"):
		fmt.Fprint(out, e.sshd)
	default:
		fmt.Fprint(out, e.git)
	}
	return nil
}

// Build turns every build away, as the cage's reads need none.
func (cageEngine) Build(context.Context, job.Image, io.Writer) error { return errors.ErrUnsupported }

// Listen turns every offer away, as the cage's reads need none.
func (cageEngine) Listen(context.Context, relay.Handler, relay.Handler) (string, func() error, error) {
	return "", nil, errors.ErrUnsupported
}

// Share turns every share away, as the cage's reads need none.
func (cageEngine) Share(context.Context, string) (string, error) { return "", errors.ErrUnsupported }

// inVM stands for the transport of a home in its VM, whose cage's folders are the VM's own.
type inVM struct{}

// Listen turns every service away, as the cage's reads need none.
func (inVM) Listen(relay.Service) (net.Listener, error) { return nil, errors.ErrUnsupported }

// theMounts are a cage's mounts as the engine names them: the home's folder read-only, the projects volume
// read-write, and a tmpfs.
var theMounts = `[` +
	`{"Type":"bind","Source":"` + fixture.HomeDir + `","Destination":"` + fixture.UserHome + `/o3s","RW":false},` +
	`{"Type":"volume","Name":"` + fixture.VMName + `_projects","Source":"/var/lib/docker/volumes/` + fixture.VMName +
	`_projects/_data","Destination":"` + fixture.UserHome + `/projects","RW":true},` +
	`{"Type":"tmpfs","Source":"","Destination":"/tmp","RW":true}` +
	`]`

// closedSSHD is what the cage's sshd says of a cage that keeps the agent and its sockets out.
const closedSSHD = "allowagentforwarding no\nallowstreamlocalforwarding no\n"

// closedGit is what the cage's git names where the editor's sign-in stays out: its server's settings turn the
// editor's authentication off, and git names no helper of the editor's.
const closedGit = `{"github.gitAuthentication": false, "git.terminalAuthentication": false}` + "\n" + gitHelpers + "\n"

// aPlace is a home on this machine.
var aPlace = Place{Name: fixture.HomeName, Home: fixture.HomeDir}

// A running cage on this machine lists its mounts by where they come from, each read-only or read-write, and after
// them the editor's connection as the cage says it stands, closed.
func TestFromMachineListsTheMountsAndTheClosedEditor(t *testing.T) {
	t.Setenv("HOME", fixture.UserHome)
	e := cageEngine{state: "running", mounts: theMounts, sshd: closedSSHD, git: closedGit}

	got, err := fromMachine(t.Context(), e, aPlace)

	want := []access.Forward{
		{What: "~/o3s", Mode: access.ReadOnly, Via: access.Engine},
		{What: "projects", Mode: access.ReadWrite, Via: access.Engine},
		{What: "tmpfs", Mode: access.ReadWrite, Via: access.Engine},
		{What: "SSH agent", Mode: access.Refused, Via: editor},
		{What: "git credentials", Mode: access.KeptOut, Via: editor},
	}
	// Require every mount and the editor's connection, in order
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("fromMachine() = %+v, %v, want %+v", got, err, want)
	}
}

// A cage whose sshd forwards the agent or its sockets, or whose git still asks the editor, lists each as forwarded, as
// a cage of an older build does.
func TestFromMachineListsAnOpenEditorForwarded(t *testing.T) {
	for name, e := range map[string]cageEngine{
		"agent forwarded":         {sshd: "allowagentforwarding yes\nallowstreamlocalforwarding no\n", git: closedGit},
		"sockets forwarded":       {sshd: "allowagentforwarding no\nallowstreamlocalforwarding all\n", git: closedGit},
		"no sshd":                 {sshd: noSSHD + "\n", git: closedGit},
		"askpass on":              {sshd: closedSSHD, git: `{"github.gitAuthentication": false}` + "\n" + gitHelpers + "\n"},
		"settings missing":        {sshd: closedSSHD, git: "\n" + gitHelpers + "\n"},
		"the editor's helper set": {sshd: closedSSHD, git: strings.Replace(closedGit, gitHelpers+"\n", gitHelpers+"\n/tmp/vscode-remote-containers-1.js\n", 1)},
	} {
		t.Run(name, func(t *testing.T) {
			e.state, e.mounts = "running", "[]"

			got, err := fromMachine(t.Context(), e, aPlace)

			// Require one of the editor's rows forwarded
			if err != nil || !slices.ContainsFunc(got, func(f access.Forward) bool { return f.Mode == access.Forwarded && f.Via == editor }) {
				t.Errorf("fromMachine() = %+v, %v, want a row forwarded through the editor", got, err)
			}
		})
	}
}

// A home in its VM lists its cage's folders as the VM's, by their paths there, since no folder of this machine
// reaches its cage.
func TestFromMachineListsAVMHomesFoldersAsTheVMs(t *testing.T) {
	t.Setenv("HOME", fixture.UserHome)
	e := cageEngine{state: "running", mounts: theMounts, sshd: closedSSHD, git: closedGit}

	got, err := fromMachine(t.Context(), e, Place{Name: fixture.HomeName, Home: fixture.HomeDir, Transport: inVM{}})

	// Require the home's folder by its path in the VM, through the VM
	if err != nil || len(got) == 0 || got[0] != (access.Forward{What: fixture.HomeDir, Mode: access.ReadOnly, Via: viaVM}) {
		t.Errorf("fromMachine() = %+v, %v, want %s read-only through the VM first", got, err, fixture.HomeDir)
	}
}

// A stopped cage hands this machine's nothing, which lists as nothing rather than unknown.
func TestFromMachineOfAStoppedCageListsNothing(t *testing.T) {
	got, err := fromMachine(t.Context(), cageEngine{state: "exited", mounts: theMounts}, aPlace)

	// Require an empty list
	if err != nil || got == nil || len(got) != 0 {
		t.Errorf("fromMachine() = %#v, %v, want an empty list", got, err)
	}
}

// An engine that gives no answer, an unreadable inspect or reads in the cage that fail leave the list unknown, rather
// than empty, with the failure.
func TestFromMachineThatFailsToReadIsUnknown(t *testing.T) {
	for name, e := range map[string]cageEngine{
		"silent engine":     {down: true},
		"unreadable mounts": {state: "running", mounts: "{"},
		"reads that fail":   {state: "running", mounts: theMounts, execDown: true},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := fromMachine(t.Context(), e, aPlace)

			// Require the failure and no list
			if err == nil || got != nil {
				t.Errorf("fromMachine() = %+v, %v, want nil and a failure", got, err)
			}
		})
	}
}

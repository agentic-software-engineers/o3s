package hostd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/access"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/job"
	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// cageEngine stands in for the Docker the home's cage runs on, answering the search for the cage with its state and
// ID, and the inspect of the cage with its Compose project and mounts.
type cageEngine struct {
	state  string
	mounts string
	down   bool
}

// Docker answers a search and an inspect of the cage, and fails the way a silent engine does where it is down.
func (e cageEngine) Docker(_ context.Context, args []string, _ io.Reader, out, _ io.Writer) error {
	// Fail as an engine that gives no answer
	if e.down {
		return errors.New("Cannot connect to the Docker daemon")
	}
	// Answer the search and the inspect, each with its line
	switch args[0] {
	case "ps":
		fmt.Fprintf(out, "%s %s\n", e.state, fixture.CageContainer)
	case "inspect":
		fmt.Fprintf(out, "%s %s\n", fixture.VMName, e.mounts)
	}
	return nil
}

// Build turns every build away, as the cage's mounts need none.
func (cageEngine) Build(context.Context, job.Image, io.Writer) error { return errors.ErrUnsupported }

// Listen turns every offer away, as the cage's mounts need none.
func (cageEngine) Listen(context.Context, relay.Handler, relay.Handler) (string, func() error, error) {
	return "", nil, errors.ErrUnsupported
}

// Share turns every share away, as the cage's mounts need none.
func (cageEngine) Share(context.Context, string) (string, error) { return "", errors.ErrUnsupported }

// theMounts are a cage's mounts as the engine names them: the home's folder read-only, the projects volume and the
// features folder read-write.
var theMounts = `[` +
	`{"Type":"bind","Source":"` + fixture.HomeDir + `","Destination":"` + fixture.UserHome + `/o3s","Mode":"ro","RW":false},` +
	`{"Type":"volume","Name":"` + fixture.VMName + `_projects","Source":"/var/lib/docker/volumes/` + fixture.VMName +
	`_projects/_data","Destination":"` + fixture.UserHome + `/projects","RW":true},` +
	`{"Type":"bind","Source":"` + fixture.HomeDir + `/.devcontainer/features","Destination":"/features","RW":true}` +
	`]`

// The running cage's mounts list by where they come from, the home's folder shortened the way a shell shows it and a
// volume by its name in the stack, each read-only or read-write, and the editor's connection after them, closed.
func TestFromMachineListsTheMountsAndTheEditor(t *testing.T) {
	t.Setenv("HOME", fixture.UserHome)

	got, err := fromMachine(t.Context(), cageEngine{state: "running", mounts: theMounts}, Place{Name: fixture.HomeName, Home: fixture.HomeDir})

	want := []access.Forward{
		{What: "~/o3s", Mode: access.ReadOnly, Via: access.Engine},
		{What: "projects", Mode: access.ReadWrite, Via: access.Engine},
		{What: "~/o3s/.devcontainer/features", Mode: access.ReadWrite, Via: access.Engine},
		{What: "SSH agent", Mode: access.Refused, Via: editor},
		{What: "git credentials", Mode: access.KeptOut, Via: editor},
	}
	// Require every mount and the editor's connection, in order
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("fromMachine() = %+v, %v, want %+v", got, err, want)
	}
}

// A stopped cage holds no mounts, and the editor's connection still lists, closed, by the way o3s attaches it.
func TestFromMachineOfAStoppedCageListsTheEditorAlone(t *testing.T) {
	got, err := fromMachine(t.Context(), cageEngine{state: "exited", mounts: theMounts}, Place{Name: fixture.HomeName, Home: fixture.HomeDir})

	// Require the editor's connection alone
	if err != nil || !slices.Equal(got, editorForwards) {
		t.Errorf("fromMachine() = %+v, %v, want %+v", got, err, editorForwards)
	}
}

// An engine that gives no answer leaves the mounts unknown, rather than empty, with its failure.
func TestFromMachineOfASilentEngineFails(t *testing.T) {
	got, err := fromMachine(t.Context(), cageEngine{down: true}, Place{Name: fixture.HomeName, Home: fixture.HomeDir})

	// Require the failure and no list
	if err == nil || got != nil {
		t.Errorf("fromMachine() = %+v, %v, want nil and the engine's failure", got, err)
	}
}

// A mount line in another shape fails, rather than listing nothing.
func TestFromMachineOfAnUnreadableInspectFails(t *testing.T) {
	_, err := fromMachine(t.Context(), cageEngine{state: "running", mounts: "{"}, Place{Name: fixture.HomeName, Home: fixture.HomeDir})

	// Require the failure
	if err == nil || !strings.Contains(err.Error(), "mounts") {
		t.Errorf("fromMachine() = %v, want a failure naming the mounts", err)
	}
}

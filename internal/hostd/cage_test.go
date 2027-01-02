package hostd

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/job"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/restart"
	"github.com/agentic-software-engineers/o3s/internal/service"
)

// engine is a Docker that answers every question with what it holds, and records the last one.
type engine struct {
	job.Transport
	says  string
	err   error
	asked *[]string
}

// Docker records the question and answers it.
func (e engine) Docker(_ context.Context, args []string, _ io.Reader, out, _ io.Writer) error {
	*e.asked = args
	_, _ = io.WriteString(out, e.says)
	return e.err
}

// crossing is a transport of a home in its VM.
type crossing struct{ relay.Transport }

// The newest container of the home's cage answers. A home on the machine shares its Docker with other homes, so the
// question names the home's stack, and a home in its VM has the VM's Docker to itself.
func TestCageAsksForTheHomesOwnContainer(t *testing.T) {
	p := Place{Home: fixture.HomeDir}
	tests := map[string]struct {
		transport relay.Transport
		scoped    bool
	}{"on the machine": {nil, true}, "in its VM": {crossing{}, false}}
	// Ask in each kind of home
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			p.Transport = tt.transport
			var asked []string

			got, err := cage(t.Context(), engine{says: "new\nold\n", asked: &asked}, p, "{{.ID}}")

			// Require the newest container's line
			if err != nil || got != "new" {
				t.Errorf("cage() = %q, %v, want %q", got, err, "new")
			}
			// Require the home's stack named where other homes share the Docker
			if slices.Contains(asked, restart.Stack(p.Home)) != tt.scoped {
				t.Errorf("cage() asked %q, want the home's stack named: %v", asked, tt.scoped)
			}
		})
	}
}

// A home without a cage, an engine that fails, and a process without an engine each hand back why the cage stays unread.
func TestCageNamesWhyItStaysUnread(t *testing.T) {
	failed := errors.New(fixture.Message)
	var asked []string
	// Require no container told apart
	if _, err := cage(t.Context(), engine{asked: &asked}, Place{}, "{{.ID}}"); !errors.Is(err, errNoCage) {
		t.Errorf("cage() without a container = %v, want %v", err, errNoCage)
	}
	// Require the engine's failure
	if _, err := cage(t.Context(), engine{err: failed, asked: &asked}, Place{}, "{{.ID}}"); !errors.Is(err, failed) {
		t.Errorf("cage() of a silent engine = %v, want %v", err, failed)
	}
	// Require a failure without an engine
	if _, err := cage(t.Context(), nil, Place{}, "{{.ID}}"); err == nil {
		t.Error("cage() without an engine = nil, want an error")
	}
}

// What the cage's features widen comes from the label the cage was built with, and stays unknown where the cage does.
func TestWidenReadsTheLabelTheCageWasBuiltWith(t *testing.T) {
	var asked []string
	id := fixture.Store + "/" + fixture.Feature

	got, err := widen(t.Context(), engine{says: `[{"id":"` + id + `","privileged":true}]` + "\n", asked: &asked}, Place{})

	// Require the feature, and the label asked for
	if err != nil || len(got) != 1 || got[0].Feature != id || !got[0].Privileged || !strings.Contains(strings.Join(asked, " "), "devcontainer.metadata") {
		t.Errorf("widen() = %+v, %v after %q, want %s privileged", got, err, asked, id)
	}
	// Require a cage without the label unknown
	if got, err := widen(t.Context(), engine{says: "\n", asked: &asked}, Place{}); err == nil || got != nil {
		t.Errorf("widen() without the label = %#v, %v, want unknown", got, err)
	}
}

// The access names what the cage's features widen beside the live policy, which stands where the cage stays unread.
func TestTheAccessStandsWhereTheCageStaysUnread(t *testing.T) {
	dir := t.TempDir()
	log := slog.New(slog.DiscardHandler)
	// Stop when the home's settings fail to write
	if c := config.New(); c.Save(dir) != nil {
		t.Fatal("Setup: the settings stay unwritten")
	}
	live := service.NewLive(service.Files{Config: filepath.Join(dir, config.File), Secrets: filepath.Join(dir, "secrets.env")}, log)
	var asked []string
	metadata := `[{"id":"` + fixture.Feature + `","privileged":true}]`

	built := accessOf(live, engine{says: metadata, asked: &asked}, Place{}, log)(t.Context())
	unread := accessOf(live, engine{err: errors.New(fixture.Message), asked: &asked}, Place{}, log)(t.Context())

	// Require the feature named, and the hosts alone where the engine fails
	if len(built.Widen) != 1 || unread.Widen != nil || len(unread.Reach) == 0 {
		t.Errorf("accessOf() widens %+v, and %+v with %d hosts where the engine fails, want the feature, and unknown with the hosts", built.Widen, unread.Widen, len(unread.Reach))
	}
}

package hostd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/access"
	"github.com/agentic-software-engineers/o3s/internal/job"
	"github.com/agentic-software-engineers/o3s/internal/restart"
	"github.com/agentic-software-engineers/o3s/internal/service"
)

// engineWait bounds what one answer about the cage waits for its engine, within the time the control socket's client
// waits for the whole answer, so a silent engine leaves the rest of the answer standing.
const engineWait = askTimeout * 2 / 3

// The reasons a cage stays unread.
var (
	errNoCage   = errors.New("the home's cage is yet to be built")
	errNoEngine = errors.New("the host process runs without the cage's engine")
)

// metadataLabel is the label the devcontainer CLI gives a cage with the metadata of everything it was built with.
const metadataLabel = "devcontainer.metadata"

// cage asks the engine the home's cage runs on for the newest container of the cage, running or stopped, and hands back
// the line the Go template makes of it. A home without a cage hands back errNoCage.
func cage(ctx context.Context, engine job.Transport, p Place, template string) (string, error) {
	// Turn away a process that runs without the engine
	if engine == nil {
		return "", errNoEngine
	}
	args := []string{"ps", "--all", "--filter", "label=com.docker.compose.service=cage"}
	// Name the home's stack on a Docker that other homes share, which a home in its VM has to itself
	if p.Transport == nil {
		args = append(args, "--filter", restart.Stack(p.Home))
	}
	var out strings.Builder
	// Hand back an engine that fails to answer
	if err := engine.Docker(ctx, append(args, "--format", template), nil, &out, io.Discard); err != nil {
		return "", fmt.Errorf("ask the engine for the cage: %w", err)
	}
	// Tell a home without a cage apart
	if out.Len() == 0 {
		return "", errNoCage
	}
	newest, _, _ := strings.Cut(out.String(), "\n")
	return strings.TrimSpace(newest), nil
}

// widen reads what each feature of the home's built cage widens, from the label the cage was built with.
func widen(ctx context.Context, engine job.Transport, p Place) ([]access.Widening, error) {
	metadata, err := cage(ctx, engine, p, fmt.Sprintf("{{.Label %q}}", metadataLabel))
	// Hand back a cage that stays unread
	if err != nil {
		return nil, err
	}
	return access.Widenings(metadata)
}

// accessOf reads what the live policy lets the cage do, and what the engine says of the built cage. A part of a cage that
// stays unread is unknown, with a log line where the home has one.
func accessOf(live *service.Live, engine job.Transport, p Place, log *slog.Logger) func(context.Context) access.Access {
	return func(ctx context.Context) access.Access {
		a := live.Access(time.Now())
		ctx, cancel := context.WithTimeout(ctx, engineWait)
		defer cancel()
		var err error
		a.Widen, err = widen(ctx, engine, p)
		// Name a cage that fails to read
		if err != nil && !errors.Is(err, errNoCage) {
			log.Warn("cage unread, listing what its features widen as unknown", "err", err)
		}
		a.FromMachine, err = fromMachine(ctx, engine, p)
		// Name mounts that fail to read
		if err != nil {
			log.Warn("cage unread, listing what this machine hands it as unknown", "err", err)
		}
		return a
	}
}

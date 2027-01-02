package hostd

import (
	"context"
	"errors"
	"io"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/job"
	"github.com/agentic-software-engineers/o3s/internal/restart"
)

// errNoCage reports a home whose engine holds no cage container.
var errNoCage = errors.New("no cage container")

// cage runs one search on the home's engine for its cage container, running or stopped, and hands back the line the Go
// template writes for the newest one.
func cage(ctx context.Context, t job.Transport, p Place, format string) (string, error) {
	// Turn away a home whose engine stays unknown
	if t == nil {
		return "", errors.New("no engine for the home")
	}
	var out strings.Builder
	args := []string{"ps", "-a", "--filter", restart.Stack(p.Home), "--filter", "label=com.docker.compose.service=cage", "--format", format}
	// Hand back an engine that gives no answer
	if err := t.Docker(ctx, args, nil, &out, io.Discard); err != nil {
		return "", err
	}
	line, _, _ := strings.Cut(out.String(), "\n")
	// Name a home whose engine holds no cage
	if strings.TrimSpace(line) == "" {
		return "", errNoCage
	}
	return line, nil
}

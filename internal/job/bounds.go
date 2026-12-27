package job

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/host"
	"github.com/agentic-software-engineers/o3s/internal/size"
)

// ErrUnbounded marks a Docker that leaves one of a job's limits unenforced, where no job runs.
var ErrUnbounded = errors.New("the job's Docker leaves limits unenforced")

// limitsDoc is where Docker's own docs show how a rootless Docker comes to enforce every limit.
const limitsDoc = "https://docs.docker.com/engine/security/rootless/tips/#limiting-resources"

// bounded checks that the transport's Docker enforces every limit a job runs under: processors, memory and processes.
// The deadline needs no check, as o3s holds it itself.
func bounded(ctx context.Context, t Transport) error {
	var out bytes.Buffer
	// Hand back a Docker that fails to say what it enforces
	if err := t.Docker(ctx, []string{"info", "--format", host.LimitsFormat}, nil, &out, io.Discard); err != nil {
		return fmt.Errorf("ask the job's Docker which limits it enforces: %w", err)
	}
	var e host.Enforced
	// Hand back an answer in another shape
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &e); err != nil {
		return fmt.Errorf("read which limits the job's Docker enforces from %q: %w", out.String(), err)
	}
	_, missing := e.Apply(size.Limits{CPUs: 1, Memory: 1, Pids: 1})
	// Name every limit the Docker leaves out, with the way to enforce it
	if len(missing) > 0 {
		return fmt.Errorf("%w: %s. A rootless Docker enforces them on cgroup v2 with systemd once user@.service delegates "+
			"the cpu, memory and pids controllers, as %s shows", ErrUnbounded, strings.Join(missing, ", "), limitsDoc)
	}
	return nil
}

//go:build unix

package cli

import (
	"context"
	"io"

	"github.com/agentic-software-engineers/o3s/internal/job"
	"github.com/agentic-software-engineers/o3s/internal/rebuild"
)

// buildHere builds a host job's image on this system's Docker with the devcontainer CLI o3s installed, the way the
// host builds one for a home on the host.
func buildHere(ctx context.Context, img job.Image, log io.Writer) error {
	cli, _ := rebuild.CLI()
	return job.Host{DevcontainerCLI: cli}.Build(ctx, img, log)
}

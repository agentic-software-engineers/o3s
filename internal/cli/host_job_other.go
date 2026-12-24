//go:build !unix

package cli

import (
	"context"
	"errors"
	"io"

	"github.com/agentic-software-engineers/o3s/internal/job"
)

// errBuildInVM reports a job's build asked of a system other than a home's VM.
var errBuildInVM = errors.New("host job build runs inside a home's VM on Linux")

// buildHere reports that the job's build belongs inside a home's VM.
func buildHere(context.Context, job.Image, io.Writer) error {
	return errBuildInVM
}

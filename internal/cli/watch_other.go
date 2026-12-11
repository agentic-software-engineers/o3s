//go:build !linux

package cli

import (
	"context"
	"errors"
	"io"

	"github.com/agentic-software-engineers/o3s/internal/oom"
)

// errWatchInVM reports a watch asked of a system other than a home's VM.
var errWatchInVM = errors.New("host watch runs inside a home's VM on Linux")

// watchHere reports that the watch belongs inside a home's VM.
func watchHere(context.Context, string, io.Writer) error {
	return errWatchInVM
}

// oomWatch is absent outside Linux, whose cgroups alone the watch reads.
func oomWatch(string) func(context.Context, func(oom.Kill)) error {
	return nil
}

//go:build !linux && !darwin && !windows

package cli

import (
	"context"
	"io"
)

// handOver leaves every VM to its own manager on a host system whose engine is yet to run a home's VM.
func handOver(context.Context, string, io.Reader, io.Writer) (bool, error) {
	return false, nil
}

//go:build !linux

package cli

import (
	"context"
	"errors"
	"io"
)

// errCaptureInVM reports a capture asked of a system other than a home's VM.
var errCaptureInVM = errors.New("host capture runs inside a home's VM on Linux")

// captureHere reports that the capture belongs inside a home's VM.
func captureHere(context.Context, io.Writer) error {
	return errCaptureInVM
}

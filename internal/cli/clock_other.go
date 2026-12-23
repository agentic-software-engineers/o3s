//go:build !linux

package cli

import (
	"context"
	"errors"
	"io"
)

// errClockInVM reports a clock asked of a system other than a home's VM.
var errClockInVM = errors.New("host clock runs inside a home's VM on Linux")

// followHere reports that the clock belongs inside a home's VM.
func followHere(context.Context, io.Writer) error {
	return errClockInVM
}

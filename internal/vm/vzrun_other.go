//go:build !darwin

package vm

import (
	"context"
	"errors"
	"io"
)

// errVZOnMacOS marks a host system other than macOS, which runs a home's VM with its own engine.
var errVZOnMacOS = errors.New("a home's VM runs in Apple's Virtualization framework on macOS alone")

// RunVZ reports that the framework belongs to macOS.
func RunVZ(context.Context, string, io.Writer) error { return errVZOnMacOS }

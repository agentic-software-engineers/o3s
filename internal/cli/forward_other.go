//go:build !linux

package cli

import (
	"context"
	"errors"

	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// errForwardInVM reports a forward asked of a system other than a home's VM.
var errForwardInVM = errors.New("host forward runs inside a home's VM on Linux")

// forwardHere reports that the forward belongs inside a home's VM.
func forwardHere(context.Context, string, map[relay.Service]relay.Service) error {
	return errForwardInVM
}

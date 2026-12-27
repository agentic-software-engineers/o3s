//go:build !unix

package main

import (
	"context"
	"errors"
	"fmt"
	"net"
)

// dialJob reports that the host's job service answers on a Unix socket, which the cage's system alone serves.
func dialJob(context.Context, string) (net.Conn, error) {
	return nil, fmt.Errorf("%w: the job service answers in the cage alone", errors.ErrUnsupported)
}

//go:build !linux

package cli

import (
	"context"
	"io"
)

// handOver leaves every VM to its own engine on a host system that runs VMs in Cloud Hypervisor on Linux alone.
func handOver(context.Context, string, io.Writer) (bool, error) {
	return false, nil
}

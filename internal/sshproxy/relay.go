// Package sshproxy carries an SSH client's connection to a VM's SSH port, at the address the VM holds when it connects.
package sshproxy

import (
	"context"
	"fmt"
	"io"
	"net"
)

// Relay connects to the address and carries in to it and what it sends back to out, until the far side ends.
func Relay(ctx context.Context, addr string, in io.Reader, out io.Writer) error {
	var d net.Dialer
	c, err := d.DialContext(ctx, "tcp", addr)
	// Name the address that stays out of reach
	if err != nil {
		return fmt.Errorf("reach the VM's SSH at %s: %w", addr, err)
	}
	return Carry(c, in, out)
}

// Carry carries in to a connection and what it sends back to out, until the far side ends, and closes the connection.
func Carry(c net.Conn, in io.Reader, out io.Writer) error {
	defer c.Close()
	go func() {
		_, _ = io.Copy(c, in)
		// Tell the far side the client is done writing, so it finishes its answer
		if hc, ok := c.(interface{ CloseWrite() error }); ok {
			_ = hc.CloseWrite()
		}
	}()
	_, err := io.Copy(out, c)
	return err
}

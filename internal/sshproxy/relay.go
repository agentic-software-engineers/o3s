// Package sshproxy carries an SSH client's connection to a VM's SSH port, over a connection the VM's engine opens.
package sshproxy

import (
	"io"
	"net"
)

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

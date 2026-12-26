package broker

import (
	"bufio"
	"fmt"
	"io"
	"strings"
)

// Git answers one action of the git credential protocol: a get for a host whose binding names git with the marker of
// the bound secret as the password, every other get with no values, and every other action with silence, as the
// protocol lets a helper ignore it.
func (b Broker) Git(action string, in io.Reader, out io.Writer) error {
	attrs := readGitAttributes(in)
	// Answer a get alone, leaving a store, an erase and any later action as they came
	if action != "get" {
		return nil
	}
	host, port := hostPort(attrs["host"], impliedPort(attrs["protocol"]))
	c, ok := b.answer(Git, host, port)
	// Answer no values for a host the helper serves none of
	if host == "" || port == 0 || !ok {
		return nil
	}
	// Name the username where the request lacks one, keeping one the request names
	if attrs["username"] == "" {
		// Hand back an answer that fails to write
		if _, err := fmt.Fprintf(out, "username=%s\n", c.username); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintf(out, "password=%s\n", c.marker)
	return err
}

// readGitAttributes reads the attributes of a request up to its blank line or end, one key=value per line, the last
// value of a key standing.
func readGitAttributes(in io.Reader) map[string]string {
	attrs := map[string]string{}
	scanner := bufio.NewScanner(in)
	// Read each line until the blank one that ends the request
	for scanner.Scan() && scanner.Text() != "" {
		key, value, ok := strings.Cut(scanner.Text(), "=")
		// Keep a line that holds a key and its value
		if ok {
			attrs[key] = value
		}
	}
	return attrs
}

package broker

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/standin"
)

var (
	// ErrNotFound is the docker credential helper protocol's fixed answer for a server the store lacks, which docker
	// reads as no credential.
	ErrNotFound = errors.New("credentials not found in native keychain")
	// errMissingServerURL is the protocol's fixed answer for a request without a server.
	errMissingServerURL = errors.New("no credentials server URL")
	// errKeptOnHost turns away a store of a real credential, naming how o3s keeps one on the host.
	errKeptOnHost = errors.New("o3s keeps registry credentials on the host: o3s secret add NAME, then bind it to the registry with o3s firewall add REGISTRY --secret NAME --helper docker")
)

// credentials is a credential as the docker credential helper protocol writes it.
type credentials struct {
	ServerURL string
	Username  string
	Secret    string
}

// Docker answers one action of the docker credential helper protocol: a get for a registry whose binding names docker
// with the marker of the bound secret as the secret and every other get with the fixed not-found error, a store of a
// marker or of a stand-in for a token the registry handed back with silence and a store of any other credential with
// a failure that names how o3s keeps it on the host, an erase with silence, as the cage keeps no credential, and a list
// with the registries it answers.
func (b Broker) Docker(action string, in io.Reader, out io.Writer) error {
	// Carry out the action the protocol names
	switch action {
	case "get":
		data, err := io.ReadAll(in)
		// Hand back a request that fails to read
		if err != nil {
			return err
		}
		server := strings.TrimSpace(string(data))
		// Turn away a request without a server
		if server == "" {
			return errMissingServerURL
		}
		host, port := serverHost(server)
		cred, ok := b.answer(Docker, host, port)
		// Answer a registry the helper serves none of as the store lacking it
		if !ok {
			return ErrNotFound
		}
		return json.NewEncoder(out).Encode(credentials{ServerURL: server, Username: cred.username, Secret: cred.marker}) //nolint:gosec // the secret the protocol carries is the marker
	case "store":
		var c credentials
		// Turn away a request that fails to read
		if err := json.NewDecoder(in).Decode(&c); err != nil {
			return err
		}
		host, port := serverHost(c.ServerURL)
		// Take back the marker the helper hands out for the registry, or the stand-in a login stores for the token the
		// registry handed back, and turn away every other credential
		if !standin.Is(c.Secret) || !b.Hands(Docker, host, port) {
			return errKeptOnHost
		}
		return nil
	case "erase":
		_, err := io.Copy(io.Discard, in)
		return err
	case "list":
		list := map[string]string{}
		// Name each registry the helper serves
		for _, h := range b.registries(Docker) {
			cred, _ := b.answerOf(h, names(Docker))
			list[h.Name] = cred.username
		}
		return json.NewEncoder(out).Encode(list)
	case "version":
		_, err := fmt.Fprintln(out, DockerProgram)
		return err
	}
	return fmt.Errorf("%s: unknown action: %s", DockerProgram, action)
}

// serverHost reads the host and port of a server as docker names it, an address with its scheme or a bare host with
// an optional port, on the port HTTPS implies where it names none.
func serverHost(server string) (string, int) {
	// Read a bare host as the authority of an address
	if !strings.Contains(server, "://") {
		server = "https://" + server
	}
	u, err := url.Parse(server)
	// Name no host for a server that fails to read
	if err != nil {
		return "", 0
	}
	return hostPort(u.Host, impliedPort(u.Scheme))
}

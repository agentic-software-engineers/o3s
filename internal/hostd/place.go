package hostd

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/agentic-software-engineers/o3s/internal/blocked"
	"github.com/agentic-software-engineers/o3s/internal/grants"
	"github.com/agentic-software-engineers/o3s/internal/host"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/relay"
	"github.com/agentic-software-engineers/o3s/internal/rights"
	"github.com/agentic-software-engineers/o3s/internal/tokenscopes"
)

// maxSocketPath is the longest socket path every system the host may run takes: 104 bytes on macOS and the BSDs,
// 108 on Linux, less the closing zero.
const maxSocketPath = 103

// longestSocket is the longest socket name the host process places in its folder.
const longestSocket = "control.sock"

// ErrPathTooLong reports a socket folder whose socket paths outgrow the kernel's limit.
var ErrPathTooLong = errors.New("socket path too long")

// Place is where a home's host process keeps its sockets, its lock and its logs.
type Place struct {
	// Name is the home's name, which names the folders below.
	Name string
	// Home is the home's folder.
	Home string
	// State is the home's own state folder, which holds the lock and the logs.
	State string
	// Sockets is the folder the control socket lives in.
	Sockets string
	// Build is the folder of the sockets the builds of the cage's image reach, apart from the cage's.
	Build string
	// Cage is the folder of the sockets the cage reaches, which the cage mounts.
	Cage string
	// Transport carries the connections of the cage and its builds for a home in its VM, and their folders carry them
	// otherwise.
	Transport relay.Transport
}

// Locate works out where the host process of a home, by its name and its folder, keeps its files, and leaves the disk
// as it stands, so a view reaches the process by reading alone.
func Locate(name, home string) Place {
	return Place{
		Name: name, Home: home, State: paths.Home(name), Sockets: paths.Sockets(name),
		Build: paths.BuildSockets(name), Cage: paths.CageSockets(name),
	}
}

// PlaceOf settles where the host process of a home, by its name and its folder, keeps its files, making the folders open
// to their owner alone.
func PlaceOf(name, home string) (Place, error) {
	p := Locate(name, home)
	// Turn away a folder whose socket paths the kernel would cut short
	for _, path := range []string{filepath.Join(p.Sockets, longestSocket), filepath.Join(p.Cage, longestSocket), filepath.Join(p.Build, relay.SocketName(relay.BuildProxy))} {
		// Name the first path past the limit
		if len(path) > maxSocketPath {
			return Place{}, fmt.Errorf("%w: %s", ErrPathTooLong, path)
		}
	}
	// Make each folder, open to its owner alone
	for _, dir := range []string{p.State, p.Sockets, p.Build, p.Cage} {
		// Hand back a folder that fails to close to its owner
		if err := paths.Private(dir); err != nil {
			return Place{}, err
		}
	}
	return p, nil
}

// Lock is the file the process holds while it runs.
func (p Place) Lock() string { return filepath.Join(p.State, "host.lock") }

// Boot is the file that names the boot the home's last process started in.
func (p Place) Boot() string { return filepath.Join(p.State, "boot") }

// Control is the socket the CLI reaches the process on.
func (p Place) Control() string { return filepath.Join(p.Sockets, "control.sock") }

// Log is the process's log.
func (p Place) Log() string { return filepath.Join(p.State, "host.log") }

// Grants is the file that holds the real tokens of the home's sign-ins, in the home's state folder, which the cage
// never mounts.
func (p Place) Grants() string { return filepath.Join(p.State, grants.File) }

// MarkerKey is the file that holds the key each secret's marker derives from, in the home's state folder, which the cage
// never mounts.
func (p Place) MarkerKey() string { return filepath.Join(p.State, host.MarkerKeyFile) }

// Audit is the file that holds every decision as an OCSF event, one to a line, while the home's settings ask for it.
func (p Place) Audit() string { return filepath.Join(p.State, "audit.jsonl") }

// Blocked is the record of the names the cage asked for and the firewall refused, which the menu and o3s firewall
// read.
func (p Place) Blocked() string { return filepath.Join(p.State, blocked.File) }

// Scopes is the record of the scopes the forge named for each of the home's secrets, in the home's state folder.
func (p Place) Scopes() string { return filepath.Join(p.State, tokenscopes.File) }

// Rights is the record of what each of the home's tokens may do as the host read it, in the home's state folder.
func (p Place) Rights() string { return filepath.Join(p.State, rights.File) }

// Crash is where the process's own output lands, which holds what it says before its log opens.
func (p Place) Crash() string { return filepath.Join(p.State, "host.out") }

// PlaceInVM settles where the host process of a home in its VM keeps its files, the cage's connections arriving over
// the VM's vsock, and makes the folders open to their owner alone.
func PlaceInVM(name string, v relay.VsockHost) (Place, error) {
	p := Place{Name: name, Home: paths.HomeFiles(name), State: paths.Home(name), Sockets: paths.Sockets(name), Transport: v}
	// Turn away socket paths the kernel would cut short
	for _, path := range append([]string{filepath.Join(p.Sockets, longestSocket)}, v.Paths()...) {
		// Name the first path past the limit
		if len(path) > maxSocketPath {
			return Place{}, fmt.Errorf("%w: %s", ErrPathTooLong, path)
		}
	}
	// Make each folder, open to its owner alone
	for _, dir := range []string{p.State, p.Sockets, p.Home} {
		// Hand back a folder that fails to close to its owner
		if err := paths.Private(dir); err != nil {
			return Place{}, err
		}
	}
	return p, nil
}

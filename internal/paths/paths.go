// Package paths names the folders o3s keeps on a host, following the XDG Base Directory Specification.
package paths

import (
	"os"
	"path/filepath"
	"strings"
)

// Config is where the user's own o3s files live, such as the secrets.
func Config() string {
	return base("XDG_CONFIG_HOME", ".config")
}

// State is where o3s keeps what it generates on this host and can make again.
func State() string {
	return base("XDG_STATE_HOME", ".local/state")
}

// Data is where o3s keeps the tools it installs and manages.
func Data() string {
	return base("XDG_DATA_HOME", ".local/share")
}

// Proxy is the folder of the proxy's CA, the sole folder the proxy mounts.
func Proxy() string {
	return filepath.Join(State(), "proxy")
}

// ProxyCert is the folder that holds the proxy's CA cert alone, apart from the CA's key, which the build of the cage's
// image takes the cert from.
func ProxyCert() string {
	return filepath.Join(State(), "proxy-cert")
}

// Devcontainers is where o3s keeps its own devcontainer CLI.
func Devcontainers() string {
	return filepath.Join(Data(), "devcontainers")
}

// Homes is the folder that holds the folder o3s keeps for each home.
func Homes() string {
	return filepath.Join(State(), "homes")
}

// Home is the folder o3s keeps for one home, named after the home.
func Home(name string) string {
	return filepath.Join(Homes(), name)
}

// FilesFolder is the name of the folder that holds the files of a home in its VM, on the host and in the VM alike, so the
// workspace named after its folder takes one name in both.
const FilesFolder = "o3s"

// HomeFiles is the folder on the host that holds the files of a home in its VM, from which the host serves its cage.
func HomeFiles(name string) string {
	return filepath.Join(Home(name), FilesFolder)
}

// VMs is where o3s keeps its homes' VMs, apart from the user's own.
func VMs() string {
	return filepath.Join(Data(), "vm")
}

// base hands back a base folder from its XDG variable where that is absolute, else from its default below the home folder.
func base(variable, fallback string) string {
	// Follow the variable where it names an absolute folder, as the spec asks
	if dir := os.Getenv(variable); filepath.IsAbs(dir) {
		return filepath.Join(dir, "o3s")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, fallback, "o3s")
}

// SSH is the folder of the SSH host entries o3s writes for the homes' VMs, which the user's SSH config includes.
func SSH() string {
	return filepath.Join(State(), "ssh")
}

// Sockets is the folder that holds a home's sockets: a folder of the home's own in the user's runtime folder where the
// system names one, since that folder is local and starts empty on every boot, and the home's state folder otherwise.
func Sockets(name string) string {
	// Take a folder of the home's own in the runtime folder where the system names one
	if runtime := os.Getenv("XDG_RUNTIME_DIR"); filepath.IsAbs(runtime) {
		return filepath.Join(runtime, "o3s", name)
	}
	return Home(name)
}

// BuildSockets is the subfolder of a home's sockets that the builds of its cage's image reach, apart from the cage's
// and the ones that control the host process.
func BuildSockets(name string) string {
	return filepath.Join(Sockets(name), "build")
}

// GuestCageSockets is the folder in a home's VM where the VM's forward offers the cage its sockets, as the VM's image
// names it.
const GuestCageSockets = "/run/o3s-cage"

// GuestJobSockets is the folder in a home's VM where the VM's forward offers a host job its sockets, as the VM's image
// names it.
const GuestJobSockets = "/run/o3s-job"

// GuestJobShares is the folder on a home's VM's data disk that holds the folders of the host each host job reaches
// there, as the VM's image names it.
const GuestJobShares = "/var/lib/o3s-data/jobs"

// CageSockets is the subfolder of a home's sockets that its cage reaches, apart from the sockets that control the host
// process.
func CageSockets(name string) string {
	return filepath.Join(Sockets(name), "cage")
}

// Short writes a folder below the user's home folder from ~, the way a shell shows it, and any other folder as it is.
func Short(dir string) string {
	home, err := os.UserHomeDir()
	// Keep the folder whole where the user's home folder stays unknown
	if err != nil || home == "" || dir == "" {
		return dir
	}
	// Write the home folder itself as ~
	if dir == home {
		return "~"
	}
	// Write a folder below the home folder from ~
	if rest, ok := strings.CutPrefix(dir, home+string(filepath.Separator)); ok {
		return filepath.Join("~", rest)
	}
	return dir
}

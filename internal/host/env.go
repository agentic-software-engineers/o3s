package host

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/homes"
	"github.com/agentic-software-engineers/o3s/internal/paths"
	"github.com/agentic-software-engineers/o3s/internal/size"
)

// Marker reads the placeholder a home's cage sends in place of every secret, and empty for a home that lacks one.
func Marker(home string) string {
	return valueIn(envFile(home), "O3S_MARKER")
}

// Digest reads the digest of the stack a cage made now comes from, as the home's values last held it, and empty for a
// home whose values lack one.
func Digest(dir string) string {
	return valueIn(envFile(dir), home.DigestVariable)
}

// EnvName is the file in a home's folder that holds the values compose reads, slash-separated.
const EnvName = ".devcontainer/.env"

// envFile is where a home keeps the values compose reads.
func envFile(home string) string {
	return filepath.Join(home, filepath.FromSlash(EnvName))
}

// SysboxRuntime is the runtime that runs a container in a user namespace of its own, with emulated /proc and /sys.
const SysboxRuntime = "sysbox-runc"

// Cage is how the cage runs: the runtime that starts it, the AppArmor profile it runs under, whether its processes
// keep the privileges they start with, the limits it runs within, each zero where it runs free of one, and the sums of
// the stack's files it is made from.
type Cage struct {
	Runtime         string
	AppArmorProfile string
	NoNewPrivileges bool
	Limits          size.Limits
	Sums            []byte
}

// ErrNoMarker marks a home that lacks the marker its stack's values carry, which the owner of its files draws.
var ErrNoMarker = errors.New("the home lacks its marker")

// header opens every env file o3s writes, pointing the user at the file their own variables go in.
const header = "# Generated on every start. Put your own variables in devcontainer.json.\n\n"

// Mark keeps the marker of a home whose files this machine owns, drawing one where the home lacks it, so the host process
// and the stack, wherever it runs, share one marker.
func Mark(home string) error {
	// Keep the marker the home holds
	if Marker(home) != "" {
		return nil
	}
	b := make([]byte, 32)
	// Hand back randomness that fails to draw
	if _, err := rand.Read(b); err != nil {
		return err
	}
	return Keep(home, "o3s-"+hex.EncodeToString(b))
}

// Keep keeps the marker the owner of a home's files drew, writing it where the home holds another one or none, and
// leaving the values beside a marker that matches.
func Keep(home, marker string) error {
	// Leave a home that holds the marker as it is
	if Marker(home) == marker {
		return nil
	}
	// Hand back a stack folder that fails to appear
	if err := os.MkdirAll(filepath.Dir(envFile(home)), 0o755); err != nil { //nolint:gosec // the cage's user reads the stack through its mount
		return err
	}
	return atomicfile.Write(envFile(home), []byte(header+"O3S_MARKER="+marker+"\n"), 0o644)
}

// Env writes the values compose reads at create time into a home's folder, on the machine its stack runs on: the stack's
// name and the cage's runtime, confinement and limits among them, with the marker the home holds. It hands back the
// digest of the stack a cage made now comes from, which it writes beside them. Every limit is written as a number, since
// compose turns an empty one away, and a zero leaves it unset.
func Env(r homes.Record, cage Cage) (string, error) {
	marker := Marker(r.Path)
	// Turn away a home whose owner is yet to draw its marker
	if marker == "" {
		return "", fmt.Errorf("%w in %s", ErrNoMarker, r.Path)
	}
	var buf bytes.Buffer
	buf.WriteString(header)
	fmt.Fprintf(&buf, "O3S_STACK=%s\n", r.Stack())
	fmt.Fprintf(&buf, "O3S_MARKER=%s\n", marker)
	fmt.Fprintf(&buf, "O3S_PROXY_DIR=%s\nO3S_SOCKETS=%s\n", paths.Proxy(), cageSockets(r))
	fmt.Fprintf(&buf, "O3S_RUNTIME=%s\n", cage.Runtime)
	fmt.Fprintf(&buf, "O3S_APPARMOR_PROFILE=%s\n", cage.AppArmorProfile)
	fmt.Fprintf(&buf, "O3S_NO_NEW_PRIVILEGES=%t\n", cage.NoNewPrivileges)
	fmt.Fprintf(&buf, "O3S_CPUS=%d\nO3S_MEMORY=%d\nO3S_PIDS=%d\n", cage.Limits.CPUs, cage.Limits.Memory, cage.Limits.Pids)
	digest := home.Digest(cage.Sums, buf.Bytes())
	fmt.Fprintf(&buf, "%s=%s\n", home.DigestVariable, digest)
	return digest, atomicfile.Write(envFile(r.Path), buf.Bytes(), 0o644)
}

// cageSockets is the folder the cage mounts its sockets from: the one the VM's forward offers them in for a home its
// host pushed into the VM, and the home's own otherwise.
func cageSockets(r homes.Record) string {
	// Take the forward's folder in the home's VM
	if r.Guest {
		return paths.GuestCageSockets
	}
	return paths.CageSockets(r.Name)
}

// valueIn reads the value of a variable an env file holds, and empty where the file lacks it.
func valueIn(path, name string) string {
	data, err := os.ReadFile(path)
	// Read a missing file as one that lacks the variable
	if err != nil {
		return ""
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	// Look at every line for the variable
	for sc.Scan() {
		// Take the variable's value
		if value, ok := strings.CutPrefix(sc.Text(), name+"="); ok {
			return value
		}
	}
	return ""
}

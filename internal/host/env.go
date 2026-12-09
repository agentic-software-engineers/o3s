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
	return markerIn(envFile(home))
}

// envFile is where a home keeps the values compose reads.
func envFile(home string) string {
	return filepath.Join(home, ".devcontainer", ".env")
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
	return atomicfile.Write(envFile(home), []byte(header+"O3S_MARKER=o3s-"+hex.EncodeToString(b)+"\n"), 0o644)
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
	fmt.Fprintf(&buf, "O3S_PROXY_DIR=%s\nO3S_SOCKETS=%s\n", paths.Proxy(), paths.CageSockets(r.Name))
	fmt.Fprintf(&buf, "O3S_RUNTIME=%s\n", cage.Runtime)
	fmt.Fprintf(&buf, "O3S_APPARMOR_PROFILE=%s\n", cage.AppArmorProfile)
	fmt.Fprintf(&buf, "O3S_NO_NEW_PRIVILEGES=%t\n", cage.NoNewPrivileges)
	fmt.Fprintf(&buf, "O3S_CPUS=%d\nO3S_MEMORY=%d\nO3S_PIDS=%d\n", cage.Limits.CPUs, cage.Limits.Memory, cage.Limits.Pids)
	digest := home.Digest(cage.Sums, buf.Bytes())
	fmt.Fprintf(&buf, "%s=%s\n", home.DigestVariable, digest)
	return digest, atomicfile.Write(envFile(r.Path), buf.Bytes(), 0o644)
}

// markerIn reads the marker an env file holds, and empty where the file lacks one.
func markerIn(path string) string {
	data, err := os.ReadFile(path)
	// Read a missing file as one that lacks a marker
	if err != nil {
		return ""
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	// Look at every line for the marker
	for sc.Scan() {
		// Take the marker's value
		if value, ok := strings.CutPrefix(sc.Text(), "O3S_MARKER="); ok {
			return value
		}
	}
	return ""
}

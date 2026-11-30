package host

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
	"github.com/agentic-software-engineers/o3s/internal/paths"
)

// Marker reads the placeholder a home's cage sends in place of every secret, and empty for a home that lacks one.
func Marker(home string) string {
	return valueIn(envFile(home), "O3S_MARKER")
}

// envFile is where a home keeps the values compose reads.
func envFile(home string) string {
	return filepath.Join(home, ".devcontainer", ".env")
}

// SysboxRuntime is the runtime that runs a container in a user namespace of its own, with emulated /proc and /sys.
const SysboxRuntime = "sysbox-runc"

// Cage is how the cage runs: the runtime that starts it, the AppArmor profile it runs under, and whether its processes
// keep the privileges they start with.
type Cage struct {
	Runtime         string
	AppArmorProfile string
	NoNewPrivileges bool
}

// Env writes the values compose reads at create time, the stack's name and the cage's runtime and confinement among
// them, keeping the marker the cage already holds.
func Env(home, stack string, cage Cage) error {
	path := envFile(home)
	marker := valueIn(path, "O3S_MARKER")
	// Draw a new marker where the home lacks one
	if marker == "" {
		b := make([]byte, 32)
		// Hand back randomness that fails to draw
		if _, err := rand.Read(b); err != nil {
			return err
		}
		marker = "o3s-" + hex.EncodeToString(b)
	}
	var buf bytes.Buffer
	fmt.Fprintln(&buf, "# Generated on every start. Put your own variables in devcontainer.json.")
	fmt.Fprintln(&buf)
	fmt.Fprintf(&buf, "O3S_STACK=%s\n", stack)
	fmt.Fprintf(&buf, "O3S_MARKER=%s\n", marker)
	fmt.Fprintf(&buf, "O3S_PROXY_DIR=%s\nO3S_SOCKETS=%s\n", paths.Proxy(), paths.CageSockets(home))
	fmt.Fprintf(&buf, "O3S_RUNTIME=%s\n", cage.Runtime)
	fmt.Fprintf(&buf, "O3S_APPARMOR_PROFILE=%s\n", cage.AppArmorProfile)
	fmt.Fprintf(&buf, "O3S_NO_NEW_PRIVILEGES=%t\n", cage.NoNewPrivileges)
	return atomicfile.Write(path, buf.Bytes(), 0o644)
}

// valueIn reads the value an env file holds for the key, and empty where the file lacks it.
func valueIn(path, key string) string {
	data, err := os.ReadFile(path)
	// Read a missing file as one that lacks the key
	if err != nil {
		return ""
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	// Look at every line for the key
	for sc.Scan() {
		// Take the key's value
		if value, ok := strings.CutPrefix(sc.Text(), key+"="); ok {
			return value
		}
	}
	return ""
}

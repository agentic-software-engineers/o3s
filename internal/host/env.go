package host

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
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

// header opens every env file o3s writes, pointing the user at the file their own variables go in.
const header = "# Generated on every start. Put your own variables in devcontainer.json.\n\n"

// Env writes the values compose reads at create time into a home's folder, on the machine its stack runs on: the stack's
// name, the cage's runtime, confinement and limits, and the sum of the proxy's cert among them. It hands back the digest of the stack a cage made now
// comes from, which it writes beside them. Every limit is written as a number, since compose turns an empty one away,
// and a zero leaves it unset.
func Env(r homes.Record, cage Cage) (string, error) {
	var buf bytes.Buffer
	buf.WriteString(header)
	fmt.Fprintf(&buf, "O3S_STACK=%s\n", r.Stack())
	fmt.Fprintf(&buf, "O3S_PROXY_DIR=%s\nO3S_PROXY_CERT_DIR=%s\nO3S_SOCKETS=%s\n", paths.Proxy(), proxyCert(r), cageSockets(r))
	fmt.Fprintf(&buf, "O3S_RUNTIME=%s\n", cage.Runtime)
	fmt.Fprintf(&buf, "O3S_APPARMOR_PROFILE=%s\n", cage.AppArmorProfile)
	fmt.Fprintf(&buf, "O3S_NO_NEW_PRIVILEGES=%t\n", cage.NoNewPrivileges)
	fmt.Fprintf(&buf, "O3S_CPUS=%d\nO3S_MEMORY=%d\nO3S_PIDS=%d\n", cage.Limits.CPUs, cage.Limits.Memory, cage.Limits.Pids)
	fmt.Fprintf(&buf, "O3S_PROXY_CA_SUM=%s\n", certSum(proxyCert(r)))
	digest := home.Digest(cage.Sums, buf.Bytes())
	fmt.Fprintf(&buf, "%s=%s\n", home.DigestVariable, digest)
	return digest, atomicfile.Write(envFile(r.Path), buf.Bytes(), 0o644)
}

// certSum is the sum of the proxy's cert in the folder, which the build of the cage's image trusts, so a cage made with
// another CA comes from another stack, and none where the folder holds no cert yet.
func certSum(dir string) string {
	data, err := os.ReadFile(CertFile(dir))
	// Name no cert where the folder holds none yet
	if err != nil {
		return "none"
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// proxyCert is the folder that holds the proxy's cert alone, which the build of the cage's image takes it from: the one
// the view lands the cert in for a home its host pushed into the VM, and the one the CA shares its cert to otherwise.
func proxyCert(r homes.Record) string {
	// Take the folder the view lands the cert in, which holds that cert alone
	if r.Guest {
		return paths.Proxy()
	}
	return paths.ProxyCert()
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

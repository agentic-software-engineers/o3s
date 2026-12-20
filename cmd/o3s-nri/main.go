// Command o3s-nri is a plugin the engine inside the cage runs for every container it creates: it hands the container the
// cage's CA bundle, which holds the proxy's CA, and points the trust variables tools read at it.
package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/containerd/nri/pkg/api"
	"github.com/containerd/nri/pkg/stub"

	"github.com/agentic-software-engineers/o3s/internal/home"
	"github.com/agentic-software-engineers/o3s/internal/selfcopy"
)

// Where the bundle lives in the cage and where every container finds it.
const (
	// cageBundle is the cage's own bundle, the system's CAs and the proxy's.
	cageBundle = "/etc/ssl/certs/ca-certificates.crt"
	// containerBundle is a path of its own, so the container's system bundle stays its own to rebuild.
	containerBundle = "/etc/ssl/o3s/ca-bundle.crt"
)

// systemBundles are the bundles images name in a trust variable for the system's CAs, which a container reads as the
// system's store and the plugin points at the cage's bundle instead.
var systemBundles = map[string]bool{
	"/etc/pki/tls/certs/ca-bundle.crt":   true,
	"/etc/ssl/ca-bundle.pem":             true,
	"/etc/ssl/cert.pem":                  true,
	"/etc/ssl/certs/ca-certificates.crt": true,
}

// trustVariables are the variables tools read their trusted CAs from ahead of the system store, as the cage sets them.
var trustVariables = home.TrustVariables()

func main() {
	copied, err := copyCommand(os.Args[1:])
	// Report a copy that fails
	if err != nil {
		fmt.Fprintln(os.Stderr, "o3s-nri:", err)
		os.Exit(1)
	}
	// End once the plugin has copied itself
	if copied {
		return
	}
	s, err := stub.New(plugin{})
	// Report a plugin that fails to set up
	if err != nil {
		fmt.Fprintln(os.Stderr, "o3s-nri:", err)
		os.Exit(1)
	}
	// Report a plugin that stops on a failure
	if err := s.Run(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, "o3s-nri:", err)
		os.Exit(1)
	}
}

// copyCommand copies the plugin into the folder a command line of copy and that folder names, as the stack's tool
// service hands it to the cage, and reports whether the command line asked for the copy.
func copyCommand(args []string) (bool, error) {
	// Leave the plugin to the engine, which starts it with no command line of this form
	if len(args) != 2 || args[0] != "copy" {
		return false, nil
	}
	return true, selfcopy.Into(args[1])
}

// plugin answers the engine's creation of a container.
type plugin struct{}

// CreateContainer hands the new container the cage's bundle and the trust variables.
func (plugin) CreateContainer(_ context.Context, _ *api.PodSandbox, ctr *api.Container) (*api.ContainerAdjustment, []*api.ContainerUpdate, error) { //nolint:unparam // the plugin interface fixes the results
	return trust(ctr), nil, nil
}

// trust is the adjustment that mounts the cage's bundle read-only and points at it every trust variable the container
// leaves open or sets to a system bundle, keeping a bundle of the container's own choice.
func trust(ctr *api.Container) *api.ContainerAdjustment {
	adj := &api.ContainerAdjustment{}
	adj.AddMount(&api.Mount{Type: "bind", Source: cageBundle, Destination: containerBundle, Options: []string{"ro"}})
	own := map[string]bool{}
	// Note every variable the container sets to a bundle of its own choice
	for _, kv := range ctr.GetEnv() {
		name, value, _ := strings.Cut(kv, "=")
		own[name] = !systemBundles[value]
	}
	// Point each trust variable the container leaves open at the bundle
	for _, name := range trustVariables {
		// Keep a variable the container sets itself
		if !own[name] {
			adj.AddEnv(name, containerBundle)
		}
	}
	return adj
}

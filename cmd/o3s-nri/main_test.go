package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/containerd/nri/pkg/api"
)

// A container gets the cage's bundle, read-only, and every trust variable pointing at it.
func TestTrustGivesTheBundleAndEveryVariable(t *testing.T) {
	adj := trust(&api.Container{Env: []string{"PATH=/usr/bin"}})

	// Require the bundle mounted read-only where the variables point
	if len(adj.Mounts) != 1 || adj.Mounts[0].Source != cageBundle || adj.Mounts[0].Destination != containerBundle ||
		len(adj.Mounts[0].Options) != 1 || adj.Mounts[0].Options[0] != "ro" {
		t.Fatalf("mounts = %v, want %s read-only at %s", adj.Mounts, cageBundle, containerBundle)
	}
	got := map[string]string{}
	// Collect every variable the adjustment sets
	for _, kv := range adj.Env {
		got[kv.Key] = kv.Value
	}
	// Require every trust variable on the bundle
	for _, name := range trustVariables {
		// Report a variable off the bundle
		if got[name] != containerBundle {
			t.Errorf("%s = %q, want %s", name, got[name], containerBundle)
		}
	}
}

// A trust variable the container sets itself stays the container's own.
func TestTrustKeepsAContainersOwnVariable(t *testing.T) {
	adj := trust(&api.Container{Env: []string{"SSL_CERT_FILE=/etc/own.pem"}})

	// Require the adjustment to leave the variable alone
	for _, kv := range adj.Env {
		// Report an adjustment that sets the container's variable
		if kv.Key == "SSL_CERT_FILE" {
			t.Errorf("SSL_CERT_FILE set to %q, want the container's own kept", kv.Value)
		}
	}
}

// A trust variable an image sets to the system's bundle points at the cage's bundle, which holds the system's CAs too.
func TestTrustTakesOverAVariableOnTheSystemBundle(t *testing.T) {
	adj := trust(&api.Container{Env: []string{"SSL_CERT_FILE=/etc/ssl/certs/ca-certificates.crt"}})

	// Require the variable on the cage's bundle
	for _, kv := range adj.Env {
		// Pass once the adjustment points the variable at the bundle
		if kv.Key == "SSL_CERT_FILE" && kv.Value == containerBundle {
			return
		}
	}
	t.Errorf("SSL_CERT_FILE kept on the system bundle, want %s", containerBundle)
}

// The plugin copies itself into the folder the copy names, as the stack's tool service hands it to the cage.
func TestCopyPutsThePluginIntoTheFolder(t *testing.T) {
	dir := t.TempDir()
	exe, _ := os.Executable()

	copied, err := copyCommand([]string{"copy", dir})

	_, statErr := os.Stat(filepath.Join(dir, filepath.Base(exe)))
	// Require the plugin in the folder
	if !copied || err != nil || statErr != nil {
		t.Errorf("copyCommand = %v, %v, copy = %v, want the plugin in %s", copied, err, statErr, dir)
	}
}

// Any other command line leaves the plugin to the engine, which starts it with none.
func TestCopyLeavesThePluginToTheEngineOtherwise(t *testing.T) {
	copied, err := copyCommand(nil)

	// Require the plugin left to run
	if copied || err != nil {
		t.Errorf("copyCommand(nil) = %v, %v, want the plugin left to run", copied, err)
	}
}

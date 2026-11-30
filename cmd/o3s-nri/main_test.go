package main

import (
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
		if kv.Key == "SSL_CERT_FILE" && kv.Value == containerBundle {
			return
		}
	}
	t.Errorf("SSL_CERT_FILE kept on the system bundle, want %s", containerBundle)
}

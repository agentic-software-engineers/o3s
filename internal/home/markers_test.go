//go:build !js

package home_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
)

// markersScript is the cage's script that exposes the secrets' markers, as the home ships it.
const markersScript = "stack/cage/markers.sh"

// runMarkers runs the cage's script in a home that holds the host's list of the secrets to expose where the test hands
// one, and the list alone, and hands back the profile it wrote.
func runMarkers(t *testing.T, filled *string) string {
	t.Helper()
	dir := t.TempDir()
	// Write the host's list where the test hands one
	if filled != nil {
		// Stop when the list stays unwritten
		if err := os.WriteFile(filepath.Join(dir, secrets.FilledFile), []byte(*filled), 0o600); err != nil {
			t.Fatalf("Setup: %v", err)
		}
	}
	profile := filepath.Join(dir, "profile.sh")
	cmd := exec.CommandContext(t.Context(), "bash", markersScript)
	cmd.Env = append(os.Environ(),
		"O3S_FILLED_FILE="+filepath.Join(dir, secrets.FilledFile),
		"O3S_PROFILE_FILE="+profile,
	)
	out, err := cmd.CombinedOutput()
	// Stop when the script fails
	if err != nil {
		t.Fatalf("markers.sh = %v\n%s", err, out)
	}
	data, _ := os.ReadFile(profile)
	return string(data)
}

// filledWith hands back the host's list of the secrets to expose, one name per line.
func filledWith(names ...string) *string {
	list := strings.Join(names, "\n") + "\n"
	return &list
}

// The cage exposes a marker for every secret the host lists, reading the list alone.
func TestMarkersExposeEverySecretTheHostLists(t *testing.T) {
	filled := filledWith(fixture.Secret, fixture.OtherSecret)

	profile := runMarkers(t, filled)

	// Require both listed secrets exposed
	if !strings.Contains(profile, "export "+fixture.Secret+"=") || !strings.Contains(profile, "export "+fixture.OtherSecret+"=") {
		t.Errorf("profile:\n%s\nwant %s and %s", profile, fixture.Secret, fixture.OtherSecret)
	}
}

// An empty list exposes no marker, so every tool turns to its own sign-in.
func TestMarkersExposeNoneForAnEmptyList(t *testing.T) {
	empty := ""

	profile := runMarkers(t, &empty)

	// Require no secret exposed
	if strings.Contains(profile, "export ") {
		t.Errorf("profile:\n%s\nwant no export", profile)
	}
}

// A home whose host is yet to list the secrets exposes no marker.
func TestMarkersExposeNoneBeforeTheHostListsTheSecrets(t *testing.T) {
	profile := runMarkers(t, nil)

	// Require no secret exposed
	if strings.Contains(profile, "export ") {
		t.Errorf("profile:\n%s\nwant no export", profile)
	}
}

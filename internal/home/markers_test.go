package home_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
)

// markersScript is the cage's script that exposes the secrets' markers, as the home ships it.
const markersScript = "stack/cage/markers.sh"

// runMarkers runs the cage's script on the hosts the changes allow, with the host's list of the secrets that hold a
// value written beside the allowlist where the test hands one, and hands back the profile it wrote.
func runMarkers(t *testing.T, filled *string, changes ...config.Change) string {
	t.Helper()
	// Skip where the JSON reader the cage ships is out of reach
	if _, err := exec.LookPath("yq"); err != nil {
		t.Skip("yq is out of reach")
	}
	dir := t.TempDir()
	c := config.New()
	// Allow every host the test names
	for _, change := range changes {
		_, _ = c.Allow(change)
	}
	// Stop when the allowlist stays unwritten
	if err := c.Save(dir); err != nil {
		t.Fatalf("Setup: %v", err)
	}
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
		"O3S_CONFIG_FILE="+filepath.Join(dir, config.File),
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

// filledWith hands back the host's list of the secrets that hold a value, one name per line.
func filledWith(names ...string) *string {
	list := strings.Join(names, "\n") + "\n"
	return &list
}

// The cage exposes markers for the secrets of the hosts it reaches, and leaves the builds' secrets out.
func TestMarkersExposeTheCagesSecretsAlone(t *testing.T) {
	filled := filledWith(fixture.Secret, fixture.OtherSecret)

	profile := runMarkers(t, filled,
		config.Change{Name: fixture.Host, Secrets: []config.Binding{{Name: fixture.Secret}}},
		config.Change{Name: fixture.OtherHost, Secrets: []config.Binding{{Name: fixture.OtherSecret}}, Phase: config.Build},
	)

	// Require the cage's secret exposed and the builds' left out
	if !strings.Contains(profile, "export "+fixture.Secret+"=") || strings.Contains(profile, fixture.OtherSecret) {
		t.Errorf("profile:\n%s\nwant %s alone", profile, fixture.Secret)
	}
}

// The cage exposes a marker only for a secret that holds a value, so a tool asks for its own sign-in where none does.
func TestMarkersLeaveOutSecretsWithoutAValue(t *testing.T) {
	filled := filledWith(fixture.Secret)

	profile := runMarkers(t, filled,
		config.Change{Name: fixture.Host, Secrets: []config.Binding{{Name: fixture.Secret}}},
		config.Change{Name: fixture.OtherHost, Secrets: []config.Binding{{Name: fixture.NewSecret}}},
	)

	// Require the secret that holds a value exposed and the empty one left out
	if !strings.Contains(profile, "export "+fixture.Secret+"=") || strings.Contains(profile, fixture.NewSecret) {
		t.Errorf("profile:\n%s\nwant %s alone", profile, fixture.Secret)
	}
}

// A home whose host is yet to list the secrets that hold a value exposes no marker.
func TestMarkersExposeNoneBeforeTheHostListsTheSecrets(t *testing.T) {
	profile := runMarkers(t, nil, config.Change{Name: fixture.Host, Secrets: []config.Binding{{Name: fixture.Secret}}})

	// Require no secret exposed
	if strings.Contains(profile, "export ") {
		t.Errorf("profile:\n%s\nwant no export", profile)
	}
}

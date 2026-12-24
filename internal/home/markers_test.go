package home_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// markersScript is the cage's script that exposes the secrets' markers, as the home ships it.
const markersScript = "stack/cage/markers.sh"

// The cage exposes markers for the secrets of the hosts it reaches, and leaves the builds' secrets out.
func TestMarkersExposeTheCagesSecretsAlone(t *testing.T) {
	// Skip where the JSON reader the cage ships is out of reach
	if _, err := exec.LookPath("yq"); err != nil {
		t.Skip("yq is out of reach")
	}
	dir := t.TempDir()
	c := config.New()
	_, _ = c.Allow(config.Change{Name: fixture.Host, Secrets: []config.Binding{{Name: fixture.Secret}}})
	_, _ = c.Allow(config.Change{Name: fixture.OtherHost, Secrets: []config.Binding{{Name: fixture.OtherSecret}}, Phase: config.Build})
	// Stop when the allowlist stays unwritten
	if err := c.Save(dir); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	profile := filepath.Join(dir, "profile.sh")
	cmd := exec.CommandContext(t.Context(), "bash", markersScript)
	cmd.Env = append(os.Environ(), "O3S_CONFIG_FILE="+filepath.Join(dir, config.File), "O3S_PROFILE_FILE="+profile)

	out, err := cmd.CombinedOutput()

	data, _ := os.ReadFile(profile)
	// Require the cage's secret exposed and the builds' left out
	if err != nil || !strings.Contains(string(data), "export "+fixture.Secret+"=") || strings.Contains(string(data), fixture.OtherSecret) {
		t.Errorf("markers.sh = %v\n%s\nprofile:\n%s\nwant %s alone", err, out, data, fixture.Secret)
	}
}

// The cage exposes no marker for a sign-in, as the host keeps its tokens and the cage holds stand-ins in their place.
func TestMarkersLeaveTheSignInsOut(t *testing.T) {
	// Skip where the JSON reader the cage ships is out of reach
	if _, err := exec.LookPath("yq"); err != nil {
		t.Skip("yq is out of reach")
	}
	dir := t.TempDir()
	c := config.New()
	_ = c.NeedOAuth(fixture.Feature, config.OAuth{Name: fixture.SignIn, Token: fixture.TokenEndpoint})
	_, _ = c.Allow(config.Change{Name: fixture.Host, Secrets: []config.Binding{{Name: fixture.Secret}, {Name: fixture.SignIn}}})
	// Stop when the allowlist stays unwritten
	if err := c.Save(dir); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	profile := filepath.Join(dir, "profile.sh")
	cmd := exec.CommandContext(t.Context(), "bash", markersScript)
	cmd.Env = append(os.Environ(), "O3S_CONFIG_FILE="+filepath.Join(dir, config.File), "O3S_PROFILE_FILE="+profile)

	out, err := cmd.CombinedOutput()

	data, _ := os.ReadFile(profile)
	// Require the secret exposed and the sign-in left out
	if err != nil || !strings.Contains(string(data), "export "+fixture.Secret+"=") || strings.Contains(string(data), fixture.SignIn) {
		t.Errorf("markers.sh = %v\n%s\nprofile:\n%s\nwant %s alone", err, out, data, fixture.Secret)
	}
}

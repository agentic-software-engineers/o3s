//go:build !js

package home_test

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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

// filledWith hands back the host's list of the secrets to expose, one line per secret.
func filledWith(lines ...string) *string {
	list := strings.Join(lines, "\n") + "\n"
	return &list
}

// exported hands back what the profile sets the variables to, once a shell reads it.
func exported(t *testing.T, profile string, names ...string) []string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "profile.sh")
	// Stop when the profile stays unwritten
	if err := os.WriteFile(path, []byte(profile), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	var shown strings.Builder
	// Print each variable on a line of its own
	for _, name := range names {
		shown.WriteString(`printf '%s\n' "${` + name + `:-}";`)
	}
	out, err := exec.CommandContext(t.Context(), "bash", "-c", `. "$1"; `+shown.String(), "bash", path).CombinedOutput() //nolint:gosec // the shell reads the profile the test wrote
	// Stop when the shell fails to read the profile
	if err != nil {
		t.Fatalf("bash = %v\n%s", err, out)
	}
	return strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
}

// The cage hands every variable the host lists the marker of its own secret, reading the list alone.
func TestMarkersHandEachVariableItsOwnMarker(t *testing.T) {
	filled := filledWith(fixture.Secret+"="+fixture.SecretMarker, fixture.OtherSecret+"="+fixture.OtherSecretMarker)

	profile := runMarkers(t, filled)

	got := exported(t, profile, fixture.Secret, fixture.OtherSecret)
	// Require each secret's own marker in its variable
	if want := []string{fixture.SecretMarker, fixture.OtherSecretMarker}; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("variables = %q, want %q, profile:\n%s", got, want, profile)
	}
}

// A line outside the list's form exposes nothing, so the profile holds names and markers alone.
func TestMarkersPassOverALineOutsideTheListsForm(t *testing.T) {
	filled := filledWith(fixture.Secret, fixture.OtherSecret+"=$(id)", fixture.NewSecret+"="+fixture.SecretValue)

	profile := runMarkers(t, filled)

	// Require no secret exposed
	if strings.Contains(profile, "export ") {
		t.Errorf("profile:\n%s\nwant no export", profile)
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

// exportLine matches a line of the profile that sets a variable to a marker.
var exportLine = regexp.MustCompile(`(?m)^export ([A-Z_][A-Z0-9_]*)="([^"]*)"$`)

// The cage and the host read the list alike, so a line the one takes the other takes, and a line the one passes over
// the other passes over.
func TestMarkersAndTheHostReadTheListAlike(t *testing.T) {
	marker := fixture.SecretMarker
	tests := map[string]string{
		"a name and its marker":     fixture.Secret + "=" + marker + "\n",
		"a stand-in of a kind":      fixture.Secret + "=kind_" + marker + "\n",
		"a stand-in of a JWT":       fixture.Secret + "=" + fixture.SignedTokenParts + marker + "\n",
		"a stand-in grown on":       fixture.Secret + "=" + marker + "-00\n",
		"a space before the name":   " " + fixture.Secret + "=" + marker + "\n",
		"a space after the marker":  fixture.Secret + "=" + marker + " \n",
		"a carriage return":         fixture.Secret + "=" + marker + "\r\n",
		"a name in lower case":      strings.ToLower(fixture.Secret) + "=" + marker + "\n",
		"a name that starts with 1": "1" + fixture.Secret + "=" + marker + "\n",
		"a value outside the form":  fixture.Secret + "=" + fixture.SecretValue + "\n",
		"a last line without break": fixture.Secret + "=" + marker,
	}
	// Read each line with both readers
	for label, line := range tests {
		t.Run(label, func(t *testing.T) {
			profile := runMarkers(t, &line)
			path := filepath.Join(t.TempDir(), secrets.FilledFile)
			// Stop when the list stays unwritten
			if err := os.WriteFile(path, []byte(line), 0o600); err != nil {
				t.Fatalf("Setup: %v", err)
			}

			host, err := secrets.ReadFilled(path)

			cage := map[string]string{}
			// Gather every variable the cage's profile sets
			for _, m := range exportLine.FindAllStringSubmatch(profile, -1) {
				cage[m[1]] = m[2]
			}
			// Require both readers to take the same pairs
			if err != nil || !maps.Equal(host, cage) {
				t.Errorf("line %q: host reads %v, %v, cage reads %v", line, host, err, cage)
			}
		})
	}
}

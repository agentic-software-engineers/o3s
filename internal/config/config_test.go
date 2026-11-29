package config_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// anUnorderedConfig hands a test a config whose hosts and stores sit out of order.
func anUnorderedConfig() config.Config {
	return config.Config{
		Stores: []config.Store{{ID: fixture.AbsentStore}, {ID: fixture.Store}},
		Hosts: []config.Host{
			{Name: fixture.Range, Ports: []int{fixture.Port}, By: []string{"user"}},
			{Name: fixture.Subdomain, Ports: []int{fixture.Port}, Secret: fixture.Secret, Inject: []string{"header", "body"}, By: []string{"user"}},
			{Name: fixture.Host, Ports: []int{fixture.OtherPort, fixture.Port}, By: []string{"user"}},
		},
	}
}

// Saving writes one stable shape, so a diff shows each change alone.
func TestSaveWritesOneStableShape(t *testing.T) {
	home := t.TempDir()
	c := anUnorderedConfig()

	err := c.Save(home)

	// Stop when the file stays unwritten
	if err != nil {
		t.Fatalf("Save(%q) = %v", home, err)
	}
	want, _ := os.ReadFile(filepath.Join("testdata", "ordered.json"))
	got, _ := os.ReadFile(filepath.Join(home, config.File))
	// Require the exact bytes, since the shape is what keeps a diff to one change
	if diff := cmp.Diff(string(want), string(got)); diff != "" {
		t.Errorf("Save(%q) wrote (-want +got):\n%s", home, diff)
	}
}

// Loading hands back what saving wrote.
func TestLoadReadsWhatSaveWrote(t *testing.T) {
	home := t.TempDir()
	saved := anUnorderedConfig()
	// Stop when the file stays unwritten
	if err := saved.Save(home); err != nil {
		t.Fatalf("Setup: Save(%q) = %v", home, err)
	}

	got, err := config.Load(home)

	// Stop when the file stays unread
	if err != nil {
		t.Fatalf("Load(%q) = %v", home, err)
	}
	// Require the saved config, in its saved order
	if diff := cmp.Diff(saved, got); diff != "" {
		t.Errorf("Load(%q) (-want +got):\n%s", home, diff)
	}
}

// Loading a folder that lacks an o3s home is turned away.
func TestLoadTurnsAwayAFolderWithoutAHome(t *testing.T) {
	home := t.TempDir()

	_, err := config.Load(home)

	// Require the refusal to name the missing home
	if !errors.Is(err, config.ErrNoHome) {
		t.Errorf("Load(%q) = %v, want ErrNoHome", home, err)
	}
}

// Loading a file that holds invalid JSON is turned away.
func TestLoadTurnsAwayAMalformedFile(t *testing.T) {
	home := t.TempDir()
	// Stop when the broken file stays unwritten
	if err := os.WriteFile(filepath.Join(home, config.File), []byte("{"), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	_, err := config.Load(home)

	// Require the broken file to stop the load
	if err == nil {
		t.Errorf("Load(%q) = nil, want an error for the broken file", home)
	}
}

// A new home offers the official and the o3s feature stores, and starts with an empty host list.
func TestNewOffersBothStoresAndNoHost(t *testing.T) {
	got := config.New()

	want := config.Config{
		Stores: []config.Store{{ID: "ghcr.io/agentic-software-engineers/devcontainer-features"}, {ID: "ghcr.io/devcontainers/features"}},
		Hosts:  []config.Host{},
	}
	// Require both stores in order and an empty allowlist
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("New() (-want +got):\n%s", diff)
	}
}

// Loading a hand-edited file holds every entry to the rules o3s writes by, and names the first
// entry that breaks one.
func TestLoadNamesTheFirstBrokenEntry(t *testing.T) {
	files := map[string]string{
		"port past the range": fmt.Sprintf(`{"hosts": [{"name": %[1]q, "ports": [%[2]d], "by": ["user"]}]}`, fixture.Host, fixture.BadPort),
		"uppercase host":      fmt.Sprintf(`{"hosts": [{"name": "Example.com", "ports": [%[1]d], "by": ["user"]}]}`, fixture.Port),
		"inject alone":        fmt.Sprintf(`{"hosts": [{"name": %[1]q, "ports": [%[2]d], "inject": ["header"], "by": ["user"]}]}`, fixture.Host, fixture.Port),
		"no port":             fmt.Sprintf(`{"hosts": [{"name": %[1]q, "ports": [], "by": ["user"]}]}`, fixture.Host),
		"nobody needs it":     fmt.Sprintf(`{"hosts": [{"name": %[1]q, "ports": [%[2]d], "by": []}]}`, fixture.Host, fixture.Port),
		"host listed twice":   fmt.Sprintf(`{"hosts": [{"name": %[1]q, "ports": [%[2]d], "by": ["user"]}, {"name": %[1]q, "ports": [%[3]d], "by": ["user"]}]}`, fixture.Host, fixture.Port, fixture.OtherPort),
		"store without an id": `{"stores": [{"id": ""}], "hosts": []}`,
		"store listed twice":  fmt.Sprintf(`{"stores": [{"id": %[1]q}, {"id": %[1]q}], "hosts": []}`, fixture.Store),
	}
	// Check every broken file in its own home
	for name, content := range files {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			// Stop when the broken file stays unwritten
			if err := os.WriteFile(filepath.Join(home, config.File), []byte(content), 0o600); err != nil {
				t.Fatalf("Setup: %v", err)
			}

			_, err := config.Load(home)

			// Require the broken entry named as a broken file
			if !errors.Is(err, config.ErrMalformed) {
				t.Errorf("Load(%s) = %v, want ErrMalformed", content, err)
			}
		})
	}
}

// A home keeps its opt-out from AppArmor through a save, and turns away any other profile.
func TestLoadKeepsTheAppArmorOptOut(t *testing.T) {
	home := t.TempDir()
	saved := config.New()
	saved.AppArmorProfile = config.Unconfined
	// Stop when the file stays unwritten
	if err := saved.Save(home); err != nil {
		t.Fatalf("Setup: Save() = %v", err)
	}

	loaded, err := config.Load(home)

	// Require the opt-out kept
	if err != nil || loaded.AppArmorProfile != config.Unconfined {
		t.Errorf("Load() = %q, %v, want unconfined", loaded.AppArmorProfile, err)
	}
	// Stop when the other profile stays unwritten
	if err := os.WriteFile(filepath.Join(home, config.File), []byte(`{"stores": [], "hosts": [], "appArmorProfile": "o3s-cage"}`), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Require any other profile turned away
	if _, err := config.Load(home); err == nil {
		t.Errorf("Load() with another profile = nil, want an error")
	}
}

// A home keeps its opt-out from the VM through a save, and turns away any other isolation.
func TestLoadKeepsTheIsolationOptOut(t *testing.T) {
	home := t.TempDir()
	saved := config.New()
	saved.Isolation = config.Process
	// Stop when the file stays unwritten
	if err := saved.Save(home); err != nil {
		t.Fatalf("Setup: Save() = %v", err)
	}

	loaded, err := config.Load(home)

	// Require the opt-out kept
	if err != nil || loaded.Isolation != config.Process {
		t.Errorf("Load() = %q, %v, want process", loaded.Isolation, err)
	}
	// Stop when the other isolation stays unwritten
	if err := os.WriteFile(filepath.Join(home, config.File), []byte(`{"stores": [], "hosts": [], "isolation": "vm"}`), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Require any other isolation turned away
	if _, err := config.Load(home); err == nil {
		t.Errorf("Load() with another isolation = nil, want an error")
	}
}

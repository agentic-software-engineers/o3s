package config_test

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/size"
)

// anUnorderedConfig hands a test a config whose hosts and stores sit out of order.
func anUnorderedConfig() config.Config {
	return config.Config{
		Stores: []config.Store{{ID: fixture.AbsentStore}, {ID: fixture.Store}},
		Hosts: []config.Host{
			{Name: fixture.Range, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}},
			{Name: fixture.Subdomain, Ports: []int{fixture.Port}, Secrets: []config.Binding{
				{Name: fixture.Secret, Inject: []string{"header", "body"}},
				{Name: fixture.OtherSecret, Inject: []string{fixture.HeaderSite}, Methods: []string{fixture.Method}, Paths: []string{fixture.PathGlob}, Exchange: config.Exchange{Path: fixture.TokenPath, Spec: config.RegistrySpec}, Helper: []string{fixture.Helper}, Expires: fixture.InAnHourText},
			}, NeededBy: config.NeededBy{Run: []string{"user"}}},
			{Name: fixture.Host, Ports: []int{fixture.OtherPort, fixture.Port}, Secrets: []config.Binding{{Name: fixture.SignIn, Inject: []string{fixture.HeaderSite}}}, NeededBy: config.NeededBy{Run: []string{"user"}}},
		},
		Jobs: []config.Job{aPullRequestJob(), aJob()},
		Keys: []config.Key{
			{Name: fixture.Key, Kind: config.KeySSH, Fingerprint: fixture.Fingerprint, Destinations: []string{fixture.SSHHost}, Namespaces: []string{fixture.Namespace}},
			{Name: fixture.OtherFingerprint, Kind: config.KeySSH, Fingerprint: fixture.OtherFingerprint, Destinations: []string{fixture.OtherSSHHost}},
		},
		OAuth: []config.OAuth{
			{Name: fixture.VerifiedSignIn, Token: fixture.TokenEndpoint, Standins: new(false), Passthrough: true, NeededBy: []string{fixture.Feature}},
			{Name: fixture.SignIn, Token: fixture.TokenEndpoint, Revoke: fixture.RevokeEndpoint, Keys: []config.KeyEndpoint{{URL: fixture.KeyEndpoint, Field: fixture.KeyField}}, NeededBy: []string{fixture.Feature}},
		},
		Resources: &config.Resources{CPUs: fixture.CageCPUs, Memory: fixture.CageMemory},
		Rights: []config.Rights{
			{Name: fixture.Secret, Read: fixture.RightsRead, Header: fixture.RightsHeader, Link: fixture.TokenSettings, Need: map[string][]string{fixture.Feature: {fixture.Right, fixture.OtherRight}}},
			{Name: fixture.SignIn, Need: map[string][]string{fixture.Feature: {fixture.Right}}},
		},
		Secrets: map[string]config.Secret{fixture.Secret: {Expires: fixture.InAnHourText}},
		VM:      &config.Resources{CPUs: fixture.VMSetCPUs, Memory: fixture.VMSetMemory},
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

// Loading a file an earlier o3s wrote takes the hosts' by lists as the run's reasons, and the next save writes them
// by phase.
func TestSaveRewritesByAsTheRunsNeededBy(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	// Stop when the home with the earlier file stays unwritten
	if err := os.CopyFS(home, os.DirFS(filepath.Join("testdata", "by"))); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	c, loadErr := config.Load(home)
	saveErr := c.Save(home)

	// Stop when the earlier file stays unread or the new one unwritten
	if loadErr != nil || saveErr != nil {
		t.Fatalf("Load(%q) = %v, Save() = %v", home, loadErr, saveErr)
	}
	want, _ := os.ReadFile(filepath.Join("testdata", "ordered.json"))
	got, _ := os.ReadFile(filepath.Join(home, config.File))
	// Require the shape o3s writes today, each host needed for the run by whom by named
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

// A new home offers the official and the o3s feature stores, and opens the registry its builds fetch features and
// images from, needed by o3s itself while the cage's image builds.
func TestNewOffersBothStoresAndTheRegistryTheBuildsNeed(t *testing.T) {
	got := config.New()

	own := config.NeededBy{Build: []string{"o3s"}}
	want := config.Config{
		Stores: []config.Store{{ID: "ghcr.io/agentic-software-engineers/devcontainer-features"}, {ID: "ghcr.io/devcontainers/features"}},
		Hosts: []config.Host{
			{Name: "ghcr.io", Ports: []int{443}, NeededBy: own},
			{Name: "pkg-containers.githubusercontent.com", Ports: []int{443}, NeededBy: own},
		},
	}
	// Require both stores in order and the registry's hosts for the build
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("New() (-want +got):\n%s", diff)
	}
}

// Loading a hand-edited file holds every entry to the rules o3s writes by, and names the first
// entry that breaks one.
func TestLoadNamesTheFirstBrokenEntry(t *testing.T) {
	files := map[string]string{
		"build listed empty":         fmt.Sprintf(`{"hosts": [{"name": %[1]q, "ports": [%[2]d], "neededBy": {"build": [], "run": ["user"]}}]}`, fixture.Host, fixture.Port),
		"by beside neededBy":         fmt.Sprintf(`{"hosts": [{"name": %[1]q, "ports": [%[2]d], "by": ["user"], "neededBy": {"run": ["user"]}}]}`, fixture.Host, fixture.Port),
		"by listed empty":            fmt.Sprintf(`{"hosts": [{"name": %[1]q, "ports": [%[2]d], "by": []}]}`, fixture.Host, fixture.Port),
		"host listed twice":          fmt.Sprintf(`{"hosts": [{"name": %[1]q, "ports": [%[2]d], "neededBy": {"run": ["user"]}}, {"name": %[1]q, "ports": [%[3]d], "neededBy": {"run": ["user"]}}]}`, fixture.Host, fixture.Port, fixture.OtherPort),
		"binding past its host":      fmt.Sprintf(`{"hosts": [{"name": %[1]q, "ports": [%[2]d], "expires": %[4]q, "secrets": [{"name": %[3]q, "expires": %[5]q}], "neededBy": {"run": ["user"]}}]}`, fixture.Host, fixture.Port, fixture.Secret, fixture.InAnHourText, fixture.InTwoHoursText),
		"binding without a name":     fmt.Sprintf(`{"hosts": [{"name": %[1]q, "ports": [%[2]d], "secrets": [{"inject": ["header"]}], "neededBy": {"run": ["user"]}}]}`, fixture.Host, fixture.Port),
		"lowercase method":           fmt.Sprintf(`{"hosts": [{"name": %[1]q, "ports": [%[2]d], "secrets": [{"name": %[3]q, "methods": ["get"]}], "neededBy": {"run": ["user"]}}]}`, fixture.Host, fixture.Port, fixture.Secret),
		"secret end in another form": fmt.Sprintf(`{"stores": [], "hosts": [], "secrets": {%[1]q: {"expires": %[2]q}}}`, fixture.Secret, fixture.Now.Format(time.DateOnly)),
		"secret named in lowercase":  fmt.Sprintf(`{"stores": [], "hosts": [], "secrets": {%[1]q: {"expires": %[2]q}}}`, strings.ToLower(fixture.Secret), fixture.InAnHourText),
		"secret bound twice":         fmt.Sprintf(`{"hosts": [{"name": %[1]q, "ports": [%[2]d], "secrets": [{"name": %[3]q}, {"name": %[3]q}], "neededBy": {"run": ["user"]}}]}`, fixture.Host, fixture.Port, fixture.Secret),
		"memory in bare bytes":       `{"stores": [], "hosts": [], "resources": {"memory": "2048"}}`,
		"negative processors":        `{"stores": [], "hosts": [], "resources": {"cpus": -1}}`,
		"neither phase":              fmt.Sprintf(`{"hosts": [{"name": %[1]q, "ports": [%[2]d], "neededBy": {}}]}`, fixture.Host, fixture.Port),
		"no port":                    fmt.Sprintf(`{"hosts": [{"name": %[1]q, "ports": [], "neededBy": {"run": ["user"]}}]}`, fixture.Host),
		"nobody named":               fmt.Sprintf(`{"hosts": [{"name": %[1]q, "ports": [%[2]d]}]}`, fixture.Host, fixture.Port),
		"pin in another form":        fmt.Sprintf(`{"hosts": [{"name": %[1]q, "ports": [%[2]d], "pins": [%[3]q], "secrets": [{"name": %[4]q}], "neededBy": {"run": ["user"]}}]}`, fixture.Host, fixture.Port, strings.TrimPrefix(fixture.Pin, "sha256/"), fixture.Secret),
		"pin of another length":      fmt.Sprintf(`{"hosts": [{"name": %[1]q, "ports": [%[2]d], "pins": [%[3]q], "secrets": [{"name": %[4]q}], "neededBy": {"run": ["user"]}}]}`, fixture.Host, fixture.Port, fixture.Pin[:len(fixture.Pin)-4]+"=", fixture.Secret),
		"pin without a secret":       fmt.Sprintf(`{"hosts": [{"name": %[1]q, "ports": [%[2]d], "pins": [%[3]q], "neededBy": {"run": ["user"]}}]}`, fixture.Host, fixture.Port, fixture.Pin),
		"port past the range":        fmt.Sprintf(`{"hosts": [{"name": %[1]q, "ports": [%[2]d], "neededBy": {"run": ["user"]}}]}`, fixture.Host, fixture.BadPort),
		"protocol the proxy lacks":   fmt.Sprintf(`{"hosts": [{"name": %[1]q, "ports": [%[2]d], "secrets": [{"name": %[3]q, "protocol": %[4]q}], "neededBy": {"run": ["user"]}}]}`, fixture.Host, fixture.Port, fixture.Secret, fixture.LoginProtocol),
		"range across a blocked one": fmt.Sprintf(`{"hosts": [{"name": %[1]q, "ports": [%[2]d], "neededBy": {"run": ["user"]}}]}`, fixture.WiderThanStandIn, fixture.Port),
		"range listed twice":         fmt.Sprintf(`{"hosts": [{"name": %[1]q, "ports": [%[3]d], "neededBy": {"run": ["user"]}}, {"name": %[2]q, "ports": [%[3]d], "neededBy": {"run": ["user"]}}]}`, fixture.Range, fixture.RangeAddress+"/24", fixture.Port),
		"reason listed twice":        fmt.Sprintf(`{"hosts": [{"name": %[1]q, "ports": [%[2]d], "neededBy": {"run": ["user", "user"]}}]}`, fixture.Host, fixture.Port),
		"reason without a name":      fmt.Sprintf(`{"hosts": [{"name": %[1]q, "ports": [%[2]d], "neededBy": {"run": [""]}}]}`, fixture.Host, fixture.Port),
		"run listed empty":           fmt.Sprintf(`{"hosts": [{"name": %[1]q, "ports": [%[2]d], "neededBy": {"build": ["user"], "run": []}}]}`, fixture.Host, fixture.Port),
		"store listed twice":         fmt.Sprintf(`{"stores": [{"id": %[1]q}, {"id": %[1]q}], "hosts": []}`, fixture.Store),
		"store without an id":        `{"stores": [{"id": ""}], "hosts": []}`,
		"uppercase host":             fmt.Sprintf(`{"hosts": [{"name": "Example.com", "ports": [%[1]d], "neededBy": {"run": ["user"]}}]}`, fixture.Port),
		"VM memory in bare bytes":    `{"stores": [], "hosts": [], "vm": {"memory": "8192"}}`,
		"VM smaller than the cage":   `{"stores": [], "hosts": [], "resources": {"memory": "8GiB"}, "vm": {"memory": "4GiB"}}`,
		"VM without processors":      `{"stores": [], "hosts": [], "vm": {"cpus": -1}}`,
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

// Loading keeps the protocol a binding names and the pins a host checks its key by.
func TestLoadKeepsABindingsProtocolAndTheHostsPins(t *testing.T) {
	home := writeHome(t, fmt.Sprintf(`{"hosts": [{"name": %[1]q, "ports": [%[2]d], "pins": [%[3]q], "secrets": [{"name": %[4]q, "protocol": %[5]q}], "neededBy": {"run": ["user"]}}]}`, fixture.Host, fixture.Port, fixture.Pin, fixture.Secret, config.HTTPS))

	c, err := config.Load(home)

	// Stop when the file stays unread
	if err != nil {
		t.Fatalf("Load() = %v", err)
	}
	h, _ := c.Find(fixture.Host)
	// Require the pin and the protocol as the file names them
	if !slices.Equal(h.Pins, []string{fixture.Pin}) || len(h.Secrets) != 1 || h.Secrets[0].Protocol != config.HTTPS {
		t.Errorf("Load() = pins %q, secrets %+v, want %q and protocol %s", h.Pins, h.Secrets, fixture.Pin, config.HTTPS)
	}
}

// A pin reads as the SHA-256 it names, and a pin in another form reads as none.
func TestParsePinReadsTheHashItNames(t *testing.T) {
	want := sha256.Sum256(nil)

	got, err := config.ParsePin(fixture.Pin)
	_, otherErr := config.ParsePin(strings.TrimPrefix(fixture.Pin, "sha256/"))

	// Require the hash of the pin, and a failure for the other form
	if err != nil || got != want || otherErr == nil {
		t.Errorf("ParsePin() = %x, %v and %v, want %x, nil and a failure", got, err, otherErr, want)
	}
}

// writeHome writes a settings file into a new home and hands back its folder.
func writeHome(t *testing.T, content string) string {
	t.Helper()
	home := t.TempDir()
	// Stop when the file stays unwritten
	if err := os.WriteFile(filepath.Join(home, config.File), []byte(content), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return home
}

// userHosts writes a settings file's host list with an entry the user needs on the HTTPS port for each name.
func userHosts(names ...string) string {
	entries := make([]string, len(names))
	// Write an entry for every name
	for i, n := range names {
		entries[i] = fmt.Sprintf(`{"name": %q, "ports": [%d], "neededBy": {"run": ["user"]}}`, n, fixture.Port)
	}
	return `{"stores": [], "hosts": [` + strings.Join(entries, ", ") + `]}`
}

// Loading a file that holds entries no rule opens names the first with the range it reaches, and the command that
// removes them all.
func TestLoadNamesTheCommandThatRemovesClosedEntries(t *testing.T) {
	first := &config.ClosedError{Host: fixture.LoopbackAddress, Range: netip.MustParsePrefix(fixture.LoopbackRange)}
	tests := map[string]struct {
		names []string
		want  string
	}{
		"one entry": {
			[]string{fixture.Host, fixture.LoopbackAddress},
			fmt.Sprintf("%s %s, %s, remove it with o3s firewall rm %s", config.File, config.ErrMalformed, first, fixture.LoopbackAddress),
		},
		"two entries": {
			[]string{fixture.LoopbackAddress, fixture.Host, fixture.MetadataAddress},
			fmt.Sprintf("%s %s, %s, remove them with o3s firewall rm %s %s", config.File, config.ErrMalformed, first, fixture.LoopbackAddress, fixture.MetadataAddress),
		},
	}
	// Load every file in its own home
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			home := writeHome(t, userHosts(tt.names...))

			_, err := config.Load(home)

			var got *config.ClosedError
			// Require a broken file that names the first closed entry and the whole command
			if !errors.Is(err, config.ErrMalformed) || !errors.As(err, &got) || *got != *first || err.Error() != tt.want {
				t.Errorf("Load() = %v, want %q", err, tt.want)
			}
		})
	}
}

// A file whose only break is an entry no rule opens loads for a removal, and the removal leaves a file that loads.
func TestLoadToRemoveReadsAFileWhoseOnlyBreakIsAClosedEntry(t *testing.T) {
	home := writeHome(t, userHosts(fixture.Host, fixture.LoopbackAddress))

	c, err := config.LoadToRemove(home)
	// Stop when the file fails to load for the removal
	if err != nil {
		t.Fatalf("LoadToRemove() = %v", err)
	}
	_, err = c.Remove(fixture.LoopbackAddress)
	// Stop when the removal is turned away
	if err != nil {
		t.Fatalf("Remove(%s) = %v", fixture.LoopbackAddress, err)
	}
	// Stop when the file stays unwritten
	if err := c.Save(home); err != nil {
		t.Fatalf("Save() = %v", err)
	}
	loaded, err := config.Load(home)

	want := []config.Host{{Name: fixture.Host, Ports: []int{fixture.Port}, NeededBy: config.NeededBy{Run: []string{"user"}}}}
	// Require the file to load with the other entry alone
	if diff := cmp.Diff(want, loaded.Hosts); err != nil || diff != "" {
		t.Errorf("Load() = %v, hosts (-want +got):\n%s", err, diff)
	}
}

// A file that breaks any rule beside the closed ranges stays broken for a removal as well.
func TestLoadToRemoveNamesEveryOtherBreak(t *testing.T) {
	content := fmt.Sprintf(`{"stores": [], "hosts": [{"name": %q, "ports": [%d], "neededBy": {"run": ["user"]}}, {"name": %q, "ports": [%d], "neededBy": {"run": ["user"]}}]}`, fixture.LoopbackAddress, fixture.Port, fixture.Host, fixture.BadPort)
	home := writeHome(t, content)

	_, err := config.LoadToRemove(home)

	// Require the file turned away as broken
	if !errors.Is(err, config.ErrMalformed) {
		t.Errorf("LoadToRemove() = %v, want ErrMalformed", err)
	}
}

// A home keeps its opt-out from AppArmor through a save, and turns away a profile outside the two it knows.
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
	if err := os.WriteFile(filepath.Join(home, config.File), []byte(`{"hosts": [], "stores": [], "appArmorProfile": "complain"}`), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Require any other profile turned away
	if _, err := config.Load(home); err == nil {
		t.Errorf("Load() with another profile = nil, want an error")
	}
}

// A home keeps its opt-out from the VM through a save, and turns away an isolation outside the two it knows.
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
	if err := os.WriteFile(filepath.Join(home, config.File), []byte(`{"hosts": [], "stores": [], "isolation": "container"}`), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Require any other isolation turned away
	if _, err := config.Load(home); err == nil {
		t.Errorf("Load() with another isolation = nil, want an error")
	}
}

// A file that names the default of a setting loads and saves as one that leaves the setting out.
func TestLoadTakesADefaultAsLeftOut(t *testing.T) {
	named, left := t.TempDir(), t.TempDir()
	// Stop when the file that names the defaults stays unwritten
	if err := os.WriteFile(filepath.Join(named, config.File), fmt.Appendf(nil, `{"appArmorProfile": %q, "hosts": [], "isolation": %q, "stores": []}`, config.CageProfile, config.VM), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Stop when the file that leaves them out stays unwritten
	if err := os.WriteFile(filepath.Join(left, config.File), []byte(`{"hosts": [], "stores": []}`), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	fromNamed, namedErr := config.Load(named)
	fromLeft, leftErr := config.Load(left)
	_ = fromNamed.Save(named)
	_ = fromLeft.Save(left)

	// Stop when either file stays unread
	if namedErr != nil || leftErr != nil {
		t.Fatalf("Load() = %v and %v, want both read", namedErr, leftErr)
	}
	// Require the same settings from both
	if diff := cmp.Diff(fromLeft, fromNamed); diff != "" {
		t.Errorf("Load() of the named defaults (-left out +named):\n%s", diff)
	}
	namedFile, _ := os.ReadFile(filepath.Join(named, config.File))
	leftFile, _ := os.ReadFile(filepath.Join(left, config.File))
	// Require the same file written from both
	if diff := cmp.Diff(string(leftFile), string(namedFile)); diff != "" {
		t.Errorf("Save() of the named defaults (-left out +named):\n%s", diff)
	}
}

// The resources a home sets read as the cage's settings, and as none where the home leaves them out.
func TestResourcesReadAsTheCagesSettings(t *testing.T) {
	set := config.Config{Resources: &config.Resources{CPUs: fixture.CageCPUs, Memory: fixture.CageMemory}}

	got, err := set.CageSettings()
	none, noneErr := config.Config{}.CageSettings()

	want := size.Settings{CPUs: fixture.CageCPUs, Memory: 2 << 30}
	// Require the sizes the resources name, and none where they are left out
	if err != nil || noneErr != nil || got != want || none != (size.Settings{}) {
		t.Errorf("CageSettings() = %+v, %v and %+v, %v, want %+v and none", got, err, none, noneErr, want)
	}
}

// The size a home sets for its VM reads as the VM's settings, and as none where the home leaves it out.
func TestTheVMSizeReadsAsTheVMsSettings(t *testing.T) {
	set := config.Config{VM: &config.Resources{CPUs: fixture.VMSetCPUs, Memory: fixture.VMSetMemory}}

	got, err := set.VMSettings()
	none, noneErr := config.Config{}.VMSettings()

	want := size.Settings{CPUs: fixture.VMSetCPUs, Memory: 8 << 30}
	// Require the sizes the VM setting names, and none where it is left out
	if err != nil || noneErr != nil || got != want || none != (size.Settings{}) {
		t.Errorf("VMSettings() = %+v, %v and %+v, %v, want %+v and none", got, err, none, noneErr, want)
	}
}

// A VM size in another shape is named by the setting it sits in.
func TestAVMSizeInAnotherShapeIsNamedAsTheVMs(t *testing.T) {
	broken := config.Config{VM: &config.Resources{Memory: "8G"}}

	_, err := broken.VMSettings()

	// Require the VM's own setting named
	if err == nil || !strings.HasPrefix(err.Error(), "vm.memory ") {
		t.Errorf("VMSettings() = %v, want an error naming vm.memory", err)
	}
}

// Settings a page hands over pass the rules a home's file passes, and break them the same way.
func TestParseHoldsSettingsToTheFileRules(t *testing.T) {
	dir := t.TempDir()
	c := config.New()
	// Stop when the home stays unwritten
	if err := c.Save(dir); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, config.File))
	loaded, _ := config.Load(dir)

	parsed, err := config.Parse(data)

	// Require the settings the file holds
	if diff := cmp.Diff(loaded, parsed); err != nil || diff != "" {
		t.Errorf("Parse() = %v, differs from Load (-want +got):\n%s", err, diff)
	}
	// Require the failure of a file with a field o3s never writes
	if _, err := config.Parse([]byte(`{"unknown": true}`)); err == nil {
		t.Error("Parse(an unknown field) = nil, want a failure")
	}
}

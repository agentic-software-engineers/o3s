package hostd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/agekey"
	"github.com/agentic-software-engineers/o3s/internal/audit"
	"github.com/agentic-software-engineers/o3s/internal/broker"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/job"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
	"github.com/agentic-software-engineers/o3s/internal/sops"
)

// The host presents to an origin the marker of the secret the home binds to the origin's host for git, as the cage's
// git does, and nothing to a host the home binds no such secret to.
func TestOriginCredentialPresentsTheBoundSecretsMarker(t *testing.T) {
	home := t.TempDir()
	c := config.New()
	c.Hosts = []config.Host{{Name: fixture.Host, Ports: []int{fixture.Port}, Secrets: []config.Binding{{Name: fixture.Secret, Helper: []string{broker.Git}}}, NeededBy: config.NeededBy{Run: []string{"user"}}}}
	// Stop on settings that fail to write
	if err := c.Save(home); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Stop on a filled list that fails to write
	if err := os.WriteFile(filepath.Join(home, secrets.FilledFile), []byte(fixture.Secret+"="+fixture.SecretMarker+"\n"), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	credential := originCredential(home)

	got, other := credential(fixture.Host), credential(fixture.OtherHost)

	// Require the bound secret's marker for its host alone
	if got == nil || *got != (job.Credential{Username: config.DefaultUsername, Password: fixture.SecretMarker}) || other != nil {
		t.Errorf("credential = %+v, %+v elsewhere, want the marker of %s for %s alone", got, other, fixture.Secret, fixture.Host)
	}
}

// Each phase of a job runs with the home's marker key, so each secret's marker matches the cage's, and opens the
// home's encrypted files with the home's own age keys.
func TestJobOptionsCarryTheHomesMarkerKeyAndAgeKeys(t *testing.T) {
	p := Place{Name: fixture.HomeName, Home: t.TempDir(), State: t.TempDir()}

	o := jobOptions(p, fixture.MarkerKey, nil, job.Git{}, nil, audit.Trail{}, nil)

	want := sops.Values{Tool: sops.Ensured{}, Keys: agekey.Dir(fixture.HomeName)}
	// Require the home's key and its age keys
	if o.MarkerKey != fixture.MarkerKey || o.Decrypter != want {
		t.Errorf("jobOptions = key %q, decrypter %#v, want %q and %#v", o.MarkerKey, o.Decrypter, fixture.MarkerKey, want)
	}
}

// A home whose cage holds no list of filled secrets yet presents an origin nothing, as the cage's git does.
func TestOriginCredentialOfAHomeWithoutAFilledListIsEmpty(t *testing.T) {
	home := t.TempDir()
	c := config.New()
	c.Hosts = []config.Host{{Name: fixture.Host, Ports: []int{fixture.Port}, Secrets: []config.Binding{{Name: fixture.Secret, Helper: []string{broker.Git}}}, NeededBy: config.NeededBy{Run: []string{"user"}}}}
	// Stop on settings that fail to write
	if err := c.Save(home); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	got := originCredential(home)(fixture.Host)

	// Require no credential
	if got != nil {
		t.Errorf("credential = %+v, want none", got)
	}
}

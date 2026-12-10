//go:build linux || darwin || windows

package vm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diskfs/go-diskfs/backend/file"
	"github.com/diskfs/go-diskfs/filesystem/iso9660"
	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// The seed is a disk labeled for the guest's first boot, holding the user's key, the guest's own host key in place of
// any other, the host name, and the instance it names.
func TestSeedHoldsTheKeysAndTheHostName(t *testing.T) {
	path := filepath.Join(t.TempDir(), seedISO)
	k := sshKeys{userPublic: fixture.PublicKey, hostPrivate: fixture.Message + "\n", hostPublic: fixture.Reply}

	err := writeSeed(path, Machine{Name: fixture.VMName}, k)

	label, files := readSeed(t, path)
	want := map[string]string{
		"user-data": "#cloud-config\nhostname: \"" + fixture.VMName + "\"\nssh_authorized_keys:\n  - \"" + fixture.PublicKey + "\"\n" +
			"ssh_genkeytypes: []\nssh_keys:\n  ed25519_private: \"" + fixture.Message + "\\n\"\n  ed25519_public: \"" + fixture.Reply + "\"\n",
		"meta-data": "instance-id: \"" + fixture.VMName + "\"\nlocal-hostname: \"" + fixture.VMName + "\"\n",
	}
	// Require the seed's label and both files whole
	if diff := cmp.Diff(want, files); err != nil || label != "cidata" || diff != "" {
		t.Errorf("writeSeed() = %v, label %q (-want +got):\n%s", err, label, diff)
	}
}

// readSeed reads a seed's label and every file at its top.
func readSeed(t *testing.T, path string) (string, map[string]string) {
	t.Helper()
	f, err := os.Open(path)
	// Stop when the seed fails to open
	if err != nil {
		t.Fatalf("open the seed: %v", err)
	}
	t.Cleanup(func() { _ = f.Close() })
	info, _ := f.Stat()
	iso, err := iso9660.Read(file.New(f, true), info.Size(), 0, 0)
	// Stop when the seed fails to read as a disk
	if err != nil {
		t.Fatalf("read the seed: %v", err)
	}
	entries, _ := iso.ReadDir(".")
	files := map[string]string{}
	// Read every file at the seed's top
	for _, e := range entries {
		data, _ := iso.ReadFile(e.Name())
		files[e.Name()] = string(data)
	}
	return strings.TrimRight(iso.Label(), "\x00 "), files
}

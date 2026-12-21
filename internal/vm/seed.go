//go:build linux || darwin || windows || js

package vm

import (
	"encoding/json"
	"errors"
	"os"

	"github.com/diskfs/go-diskfs/backend/file"
	"github.com/diskfs/go-diskfs/filesystem/iso9660"
)

// seedLabel is the label by which the guest's first boot finds its seed.
const seedLabel = "cidata"

// writeSeed writes the disk a VM's first boot reads its user's key, its own host key and its host name from. The host
// key takes the place of every other, so the guest answers with the key the host pins.
func writeSeed(path string, m Machine, k sshKeys) error {
	work, err := os.MkdirTemp("", "o3s-seed")
	// Hand back a missing place to lay the disk out in
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	return replace(path, func(f *os.File) error {
		iso, err := iso9660.Create(file.New(f, false), 0, 0, 0, work)
		// Hand back a disk that fails to start
		if err != nil {
			return err
		}
		files := map[string]string{
			"user-data": "#cloud-config\nhostname: " + quote(m.Name) + "\nssh_authorized_keys:\n  - " + quote(k.userPublic) + "\n" +
				"ssh_genkeytypes: []\nssh_keys:\n  ed25519_private: " + quote(k.hostPrivate) + "\n  ed25519_public: " + quote(k.hostPublic) + "\n",
			"meta-data": "instance-id: " + quote(m.Name) + "\nlocal-hostname: " + quote(m.Name) + "\n",
		}
		// Write every file of the seed
		for name, content := range files {
			// Hand back a file that fails to write
			if err := writeFile(iso, name, content); err != nil {
				return err
			}
		}
		return iso.Finalize(iso9660.FinalizeOptions{RockRidge: true, VolumeIdentifier: seedLabel})
	})
}

// writeFile writes one file into the seed.
func writeFile(iso *iso9660.FileSystem, name, content string) error {
	f, err := iso.OpenFile(name, os.O_CREATE|os.O_RDWR)
	// Hand back a file that fails to open
	if err != nil {
		return err
	}
	_, err = f.Write([]byte(content))
	return errors.Join(err, f.Close())
}

// quote writes a text as a quoted value the seed's format reads whole, whatever it holds.
func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

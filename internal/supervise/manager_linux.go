package supervise

import (
	"os"
	"path/filepath"
)

// New hands back the manager that runs the service as a unit of the user's systemd manager, its file among the user's
// own units.
func New(s Service) (Manager, error) {
	config := os.Getenv("XDG_CONFIG_HOME")
	// Take the folder below the user's home where the variable leaves the user's configuration unplaced
	if !filepath.IsAbs(config) {
		home, err := os.UserHomeDir()
		// Hand back a user's home folder that stays unknown
		if err != nil {
			return nil, err
		}
		config = filepath.Join(home, ".config")
	}
	_, booted := os.Stat("/run/systemd/system")
	return Systemd{
		Service: s,
		Run:     Run,
		Units:   filepath.Join(config, "systemd", "user"),
		Booted:  booted == nil,
		WSL:     os.Getenv("WSL_DISTRO_NAME") != "",
	}, nil
}

package supervise

import (
	"os"
	"os/user"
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

// NewLinger hands back the lingering of the user o3s runs as, which keeps the user's systemd manager running from boot.
func NewLinger() (Linger, error) {
	u, err := user.Current()
	// Hand back a user whose account stays unknown
	if err != nil {
		return Linger{}, err
	}
	return Linger{Run: Run, User: u.Username}, nil
}

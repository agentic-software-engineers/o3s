package supervise

import (
	"os"
	"path/filepath"
	"time"
)

// settleWithin is how long an earlier agent may take to leave the user's domain.
const settleWithin = 10 * time.Second

// New hands back the manager that runs the service as an agent in the user's launchd domain.
func New(s Service) (Manager, error) {
	home, err := os.UserHomeDir()
	// Hand back a user's home folder that stays unknown
	if err != nil {
		return nil, err
	}
	return Launchd{Service: s, Run: Run, Agents: filepath.Join(home, "Library", "LaunchAgents"), UID: os.Getuid(), Settle: settleWithin}, nil
}

// NewLinger reports a system whose service manager starts the host process at the user's login alone.
func NewLinger() (Linger, error) {
	return Linger{}, ErrLoginOnly
}

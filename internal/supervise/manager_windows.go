package supervise

import (
	"os/user"
	"path/filepath"

	"github.com/agentic-software-engineers/o3s/internal/paths"
)

// New hands back the manager that runs the service as a task of the user's own in Task Scheduler, through the
// launcher beside the service's binary.
func New(s Service) (Manager, error) {
	u, err := user.Current()
	// Hand back a user whose account stays unknown
	if err != nil {
		return nil, err
	}
	return TaskScheduler{
		Service:  s,
		Run:      Run,
		Tasks:    filepath.Join(paths.State(), "tasks"),
		Launcher: LauncherBeside(s.Binary),
		User:     u.Uid,
		Desktop:  desktopSession,
	}, nil
}

// NewLinger reports a system whose service manager starts the host process at the user's login alone.
func NewLinger() (Linger, error) {
	return Linger{}, ErrLoginOnly
}

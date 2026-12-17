package supervise

import (
	"os/user"
	"path/filepath"

	"github.com/agentic-software-engineers/o3s/internal/paths"
)

// launcherName is the windowless launcher's file, which the release ships beside the o3s binary.
const launcherName = "o3sw.exe"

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
		Launcher: filepath.Join(filepath.Dir(s.Binary), launcherName),
		User:     u.Uid,
	}, nil
}

package portable

import (
	"errors"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/project"
)

// look prints whether a folder's repository holds work its origin lacks, and then the address of its origin: a change
// in any of its worktrees, whatever its status settings hide, or a commit on a branch, a stash, a note or a worktree's
// head that no branch of origin holds. Tags stay out, since a clone keeps no record of whether its origin holds them,
// and so do files git is told to pass over and the commits inside a submodule.
const look = `cd "$1" 2>/dev/null && git rev-parse --git-dir >/dev/null 2>&1 || exit 0
changes=$(git worktree list --porcelain | sed -n 's/^worktree //p' | while read -r tree; do
  git -C "$tree" status --porcelain --untracked-files=all --ignore-submodules=none 2>/dev/null
done)
commits=$(git rev-list --max-count=1 --exclude='refs/tags/*' --exclude='refs/remotes/*' --exclude='refs/prefetch/*' --all --not --remotes=origin)
if [ -n "$changes$commits" ]; then echo ahead; else echo even; fi
git config --get remote.origin.url || true
`

// errLook marks an answer of another form than the look at a project gives.
var errLook = errors.New("the cage answered in another form")

// State is how much of a project another machine reaches.
type State struct {
	// Remote is where the project clones from, free of credentials, and empty where it has no such place.
	Remote string
	// Ahead marks a project with work its origin lacks.
	Ahead bool
}

// Look is the command that looks at the repository in a folder, and ReadState reads its answer.
func Look(folder string) []string {
	return []string{"sh", "-c", look, "sh", folder}
}

// ReadState reads what Look's command printed, and a folder without a repository as a project without a remote.
func ReadState(printed string) (State, error) {
	// Read a folder without a repository
	if printed == "" {
		return State{}, nil
	}
	word, remote, _ := strings.Cut(printed, "\n")
	// Turn away an answer of another form
	if word != "ahead" && word != "even" {
		return State{}, errLook
	}
	address, ok := project.Remote(strings.TrimSuffix(remote, "\n"))
	// Read an address no other machine clones from as none
	if !ok {
		address = ""
	}
	return State{Remote: address, Ahead: word == "ahead"}, nil
}

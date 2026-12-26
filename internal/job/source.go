package job

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/agentic-software-engineers/o3s/internal/config"
)

var (
	// ErrUnpushed marks a commit origin serves under none of the refs a job runs from.
	ErrUnpushed = errors.New("commit outside origin's refs for the job")
	// ErrNotMain marks a checkout of a job from main at another commit than the head of origin's main.
	ErrNotMain = errors.New("the checkout is not at the head of origin's main")
	// ErrNotInCopy marks a commit the read-only copy on the host lacks.
	ErrNotInCopy = errors.New("commit outside the read-only copy")
)

// mainRef is the ref a job from main runs.
const mainRef = "refs/heads/main"

// pullHeads match the refs a forge serves each pull request's head under.
var pullHeads = []string{"refs/pull/*/head", "refs/merge-requests/*/head"}

// NewSource makes the source a job runs on from the project its policy names, so the job runs in that project alone and
// on pushed code alone. The project's read-only copy lies below the folder of copies by its host, owner and name, and
// its origin is the project over HTTPS, presented with the credential where one is given. A job from main runs the
// head the cage names once it is the head of origin's main. A job from a pull request runs the head the cage names,
// once origin serves that commit as a pull request's head. The project's copy holds the commit in both cases.
func NewSource(ctx context.Context, repos Repos, j config.Job, copies string, cred *Credential, head string) (Source, error) {
	repo := filepath.Join(copies, filepath.FromSlash(j.Project))
	refs, err := repos.RemoteRefs(ctx, "https://"+j.Project, cred)
	// Hand back an origin that fails to list its refs
	if err != nil {
		return Source{}, err
	}
	var commit string
	// Take the commit by the ref the job runs from
	if j.From == config.FromMain {
		commit = refs[mainRef]
		// Turn away an origin that serves no main
		if commit == "" {
			return Source{}, fmt.Errorf("%w: origin serves no %s", ErrUnpushed, mainRef)
		}
		// Turn away a checkout at another commit than the head of origin's main
		if head != commit {
			return Source{}, fmt.Errorf("%w: origin's main is at %s, the checkout at %s", ErrNotMain, commit, head)
		}
	} else {
		// Turn away a head that origin serves as no pull request's head
		if !fullHash(head) || !pullHead(refs, head) {
			return Source{}, fmt.Errorf("%w: %q is not a pushed pull request head", ErrUnpushed, head)
		}
		commit = head
	}
	// Turn away a commit the copy lacks
	if err := repos.Holds(ctx, repo, commit); err != nil {
		return Source{}, fmt.Errorf("%w: %s in %s: %w", ErrNotInCopy, commit, repo, err)
	}
	return Source{repo: repo, commit: commit}, nil
}

// pullHead reports whether origin serves the commit as the head of a pull request.
func pullHead(refs map[string]string, commit string) bool {
	// Look through every ref origin serves
	for name, hash := range refs {
		// Take a pull request's head that names the commit
		if hash == commit && matchesAny(pullHeads, name) {
			return true
		}
	}
	return false
}

// matchesAny reports whether a ref matches one of the globs.
func matchesAny(globs []string, ref string) bool {
	// Try each glob
	for _, g := range globs {
		// Take the first glob that matches
		if config.MatchPath(g, ref) {
			return true
		}
	}
	return false
}

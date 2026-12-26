package job_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/job"
)

// pushed reads the copies on the host, its origin serving the refs given, and keeps the address it was asked for.
type pushed struct {
	job.Git
	refs  map[string]string
	asked *string
}

// RemoteRefs keeps the address and hands back the refs the origin serves.
func (p pushed) RemoteRefs(_ context.Context, url string, _ *job.Credential) (map[string]string, error) {
	// Keep the address where the test asks for it
	if p.asked != nil {
		*p.asked = url
	}
	return p.refs, nil
}

// fromMain is a job in the project that runs from main.
var fromMain = config.Job{Name: fixture.Job, Project: fixture.Project, From: config.FromMain}

// fromPullRequest is a job in the project that runs from a pull request's head.
var fromPullRequest = config.Job{Name: fixture.OtherJob, Project: fixture.Project, From: config.FromPullRequest}

// copiesOf is the folder of copies that holds a project's folder.
func copiesOf(dir string) string {
	return strings.TrimSuffix(dir, string(filepath.Separator)+filepath.FromSlash(fixture.Project))
}

// sourceOf makes the source of a commit in a project's copy the way a job from main takes it, origin's main naming the
// commit.
func sourceOf(t *testing.T, dir, commit string) job.Source {
	t.Helper()
	src, err := job.NewSource(t.Context(), pushed{refs: map[string]string{fixture.Branch: commit}}, fromMain, copiesOf(dir), nil, commit)
	// Stop when the source stays unmade
	if err != nil {
		t.Fatalf("Setup: NewSource = %v", err)
	}
	return src
}

// A job's source comes from its project alone: the copy in the project's folder and the project's origin.
func TestNewSourceTakesTheProjectFromThePolicy(t *testing.T) {
	dir, commit := commitFiles(t, map[string]string{fixture.LockFile: fixture.Job})
	var asked string

	src, err := job.NewSource(t.Context(), pushed{refs: map[string]string{fixture.Branch: commit}, asked: &asked}, fromMain, copiesOf(dir), nil, commit)

	// Require the project's copy and origin
	if err != nil || src.Repo() != dir || asked != fixture.ProjectOrigin {
		t.Errorf("NewSource = %s, %v, asked %s, want %s and %s", src.Repo(), err, asked, dir, fixture.ProjectOrigin)
	}
}

// A job from main runs origin's main, at the head the cage names.
func TestNewSourceTakesOriginsMainForAJobFromMain(t *testing.T) {
	dir, commit := commitFiles(t, map[string]string{fixture.LockFile: fixture.Job})

	src, err := job.NewSource(t.Context(), pushed{refs: map[string]string{fixture.Branch: commit}}, fromMain, copiesOf(dir), nil, commit)

	// Require origin's main in the copy
	if err != nil || src.Commit() != commit || src.Repo() != dir {
		t.Errorf("NewSource = %s in %s, %v, want %s in %s", src.Commit(), src.Repo(), err, commit, dir)
	}
}

// A job from main runs from a checkout at the head of origin's main alone, so the user approves the commit it runs.
func TestNewSourceTurnsAwayACheckoutOffOriginsMain(t *testing.T) {
	dir, commit := commitFiles(t, map[string]string{fixture.LockFile: fixture.Job})

	_, err := job.NewSource(t.Context(), pushed{refs: map[string]string{fixture.Branch: commit}}, fromMain, copiesOf(dir), nil, fixture.OtherCommit)

	// Require the checkout turned away by its commit
	if !errors.Is(err, job.ErrNotMain) {
		t.Errorf("NewSource = %v, want %v", err, job.ErrNotMain)
	}
}

// A bundle ref that claims main makes no source by itself, as origin's main is what a job from main runs.
func TestNewSourceTurnsAwayABundlesMainOriginLacks(t *testing.T) {
	dir, commit := commitFiles(t, map[string]string{fixture.LockFile: fixture.Job})

	_, err := job.NewSource(t.Context(), pushed{refs: map[string]string{}}, fromMain, copiesOf(dir), nil, commit)

	// Require the commit turned away as unpushed
	if !errors.Is(err, job.ErrUnpushed) {
		t.Errorf("NewSource = %v, want %v", err, job.ErrUnpushed)
	}
}

// A commit the copy lacks makes no source, though origin names it.
func TestNewSourceTurnsAwayACommitTheCopyLacks(t *testing.T) {
	dir, _ := commitFiles(t, map[string]string{fixture.LockFile: fixture.Job})

	_, err := job.NewSource(t.Context(), pushed{refs: map[string]string{fixture.Branch: fixture.Commit}}, fromMain, copiesOf(dir), nil, fixture.Commit)

	// Require a failure that names the commit
	if err == nil || !errors.Is(err, job.ErrNotInCopy) {
		t.Errorf("NewSource = %v, want %v", err, job.ErrNotInCopy)
	}
}

// A pull request's head that origin serves under either forge's ref makes the source.
func TestNewSourceTakesAPushedPullRequestHead(t *testing.T) {
	// Try each forge's ref form
	for _, ref := range []string{fixture.PullHead, fixture.MergeRequestHead} {
		t.Run(ref, func(t *testing.T) {
			dir, commit := commitFiles(t, map[string]string{fixture.LockFile: fixture.Job})

			src, err := job.NewSource(t.Context(), pushed{refs: map[string]string{ref: commit}}, fromPullRequest, copiesOf(dir), nil, commit)

			// Require the head as the source's commit
			if err != nil || src.Commit() != commit {
				t.Errorf("NewSource = %s, %v, want %s", src.Commit(), err, commit)
			}
		})
	}
}

// A pull request's head that origin serves under no pull request ref is turned away, so a job runs pushed code alone.
func TestNewSourceTurnsAwayAnUnpushedPullRequestHead(t *testing.T) {
	dir, commit := commitFiles(t, map[string]string{fixture.LockFile: fixture.Job})
	refs := map[string]string{fixture.Branch: commit, fixture.PullHead: fixture.Commit}

	_, err := job.NewSource(t.Context(), pushed{refs: refs}, fromPullRequest, copiesOf(dir), nil, commit)

	// Require the head turned away as unpushed
	if !errors.Is(err, job.ErrUnpushed) {
		t.Errorf("NewSource = %v, want %v", err, job.ErrUnpushed)
	}
}

// A pull request's head named other than by its full hash is turned away.
func TestNewSourceTurnsAwayAShortHead(t *testing.T) {
	dir, commit := commitFiles(t, map[string]string{fixture.LockFile: fixture.Job})

	_, err := job.NewSource(t.Context(), pushed{refs: map[string]string{fixture.PullHead: commit}}, fromPullRequest, copiesOf(dir), nil, commit[:7])

	// Require the short head turned away
	if !errors.Is(err, job.ErrUnpushed) {
		t.Errorf("NewSource = %v, want %v", err, job.ErrUnpushed)
	}
}

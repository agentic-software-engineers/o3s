package job_test

import (
	"context"
	"errors"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/job"
)

// pushed reads the copies on the host, its origin serving the refs given.
type pushed struct {
	job.Git
	refs map[string]string
}

// RemoteRefs hands back the refs the origin serves.
func (p pushed) RemoteRefs(context.Context, string, *job.Credential) (map[string]string, error) {
	return p.refs, nil
}

// fromMain is a job that runs from main.
var fromMain = config.Job{Name: fixture.Job, From: config.FromMain}

// fromPullRequest is a job that runs from a pull request's head.
var fromPullRequest = config.Job{Name: fixture.OtherJob, From: config.FromPullRequest}

// sourceOf makes the source of a commit in a copy the way a job from main takes it, origin's main naming the commit.
func sourceOf(t *testing.T, repo, commit string) job.Source {
	t.Helper()
	src, err := job.NewSource(t.Context(), pushed{refs: map[string]string{fixture.Branch: commit}}, fromMain, repo, job.Origin{URL: fixture.Origin}, "")
	// Stop when the source stays unmade
	if err != nil {
		t.Fatalf("Setup: NewSource = %v", err)
	}
	return src
}

// A job from main runs origin's main, whatever head the cage names.
func TestNewSourceTakesOriginsMainForAJobFromMain(t *testing.T) {
	dir, commit := commitFiles(t, map[string]string{fixture.LockFile: fixture.Job})

	src, err := job.NewSource(t.Context(), pushed{refs: map[string]string{fixture.Branch: commit}}, fromMain, dir, job.Origin{URL: fixture.Origin}, fixture.Commit)

	// Require origin's main in the copy
	if err != nil || src.Commit() != commit || src.Repo() != dir {
		t.Errorf("NewSource = %s in %s, %v, want %s in %s", src.Commit(), src.Repo(), err, commit, dir)
	}
}

// A bundle ref that claims main makes no source by itself, as origin's main is what a job from main runs.
func TestNewSourceTurnsAwayABundlesMainOriginLacks(t *testing.T) {
	dir, commit := commitFiles(t, map[string]string{fixture.LockFile: fixture.Job})

	_, err := job.NewSource(t.Context(), pushed{refs: map[string]string{}}, fromMain, dir, job.Origin{URL: fixture.Origin}, commit)

	// Require the commit turned away as unpushed
	if !errors.Is(err, job.ErrUnpushed) {
		t.Errorf("NewSource = %v, want %v", err, job.ErrUnpushed)
	}
}

// A commit the copy lacks makes no source, though origin names it.
func TestNewSourceTurnsAwayACommitTheCopyLacks(t *testing.T) {
	dir, _ := commitFiles(t, map[string]string{fixture.LockFile: fixture.Job})

	_, err := job.NewSource(t.Context(), pushed{refs: map[string]string{fixture.Branch: fixture.Commit}}, fromMain, dir, job.Origin{URL: fixture.Origin}, "")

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

			src, err := job.NewSource(t.Context(), pushed{refs: map[string]string{ref: commit}}, fromPullRequest, dir, job.Origin{URL: fixture.Origin}, commit)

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

	_, err := job.NewSource(t.Context(), pushed{refs: refs}, fromPullRequest, dir, job.Origin{URL: fixture.Origin}, commit)

	// Require the head turned away as unpushed
	if !errors.Is(err, job.ErrUnpushed) {
		t.Errorf("NewSource = %v, want %v", err, job.ErrUnpushed)
	}
}

// A pull request's head named other than by its full hash is turned away.
func TestNewSourceTurnsAwayAShortHead(t *testing.T) {
	dir, commit := commitFiles(t, map[string]string{fixture.LockFile: fixture.Job})

	_, err := job.NewSource(t.Context(), pushed{refs: map[string]string{fixture.PullHead: commit}}, fromPullRequest, dir, job.Origin{URL: fixture.Origin}, commit[:7])

	// Require the short head turned away
	if !errors.Is(err, job.ErrUnpushed) {
		t.Errorf("NewSource = %v, want %v", err, job.ErrUnpushed)
	}
}

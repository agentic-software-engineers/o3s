package portable_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/portable"
)

// remote is the address of the origin the test's clone names.
const remote = "https://" + fixture.Host + "/" + fixture.Repo + ".git"

// aClone makes a clone whose origin holds its one commit, and hands back its folder with a git that works in it.
func aClone(t *testing.T) (string, func(args ...string)) {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		out, err := exec.CommandContext(t.Context(), "git", append([]string{ //nolint:gosec // the test runs git on its own clone
			"-C", dir, "-c", "user.name=" + fixture.CommitName, "-c", "user.email=" + fixture.CommitEmail, "-c", "commit.gpgsign=false",
		}, args...)...).CombinedOutput()
		// Stop when git fails
		if err != nil {
			t.Fatalf("Setup: git %v = %v\n%s", args, err, out)
		}
	}
	git("init", "--quiet", "--initial-branch=main")
	git("commit", "--quiet", "--allow-empty", "--message=pushed")
	git("remote", "add", "origin", remote)
	git("update-ref", "refs/remotes/origin/main", "HEAD")
	return dir, git
}

// The look at a clone names its origin, and whether it holds work the origin lacks in any of the places git keeps it.
func TestLookFindsWorkTheRemoteLacks(t *testing.T) {
	for name, tt := range map[string]struct {
		work func(dir string, git func(args ...string))
		want portable.State
	}{
		"even":       {func(string, func(...string)) {}, portable.State{Remote: remote}},
		"a new file": {func(dir string, _ func(...string)) { aFile(t, dir) }, portable.State{Remote: remote, Ahead: true}},
		"a commit":   {func(_ string, git func(...string)) { git("commit", "--quiet", "--allow-empty", "--message=local") }, portable.State{Remote: remote, Ahead: true}},
		"a branch aside": {func(_ string, git func(...string)) {
			git("switch", "--quiet", "--create", "aside")
			git("commit", "--quiet", "--allow-empty", "--message=local")
			git("switch", "--quiet", "main")
		}, portable.State{Remote: remote, Ahead: true}},
		"a detached commit": {func(_ string, git func(...string)) {
			git("switch", "--quiet", "--detach")
			git("commit", "--quiet", "--allow-empty", "--message=local")
		}, portable.State{Remote: remote, Ahead: true}},
		"a stash": {func(dir string, git func(...string)) {
			aFile(t, dir)
			git("stash", "push", "--quiet", "--include-untracked")
		}, portable.State{Remote: remote, Ahead: true}},
		"no remote": {func(_ string, git func(...string)) { git("remote", "remove", "origin") }, portable.State{Ahead: true}},
		"credentials in the remote": {func(_ string, git func(...string)) {
			git("remote", "set-url", "origin", "https://"+fixture.HelperUser+":"+fixture.TokenValue+"@"+fixture.Host+"/"+fixture.Repo+".git")
		}, portable.State{Remote: remote}},
	} {
		t.Run(name, func(t *testing.T) {
			dir, git := aClone(t)
			tt.work(dir, git)

			got := lookAt(t, dir)

			// Require the state of the clone
			if got != tt.want {
				t.Errorf("the look found %+v, want %+v", got, tt.want)
			}
		})
	}
}

// A repository without a commit reads as one that holds nothing to push, and a folder without a repository, or none at
// all, as a project without a remote.
func TestLookReadsAFolderWithoutWork(t *testing.T) {
	empty := t.TempDir()
	// Stop when the repository stays unmade
	if out, err := exec.CommandContext(t.Context(), "git", "init", "--quiet", empty).CombinedOutput(); err != nil {
		t.Fatalf("Setup: git init = %v\n%s", err, out)
	}
	// Look at each folder
	for _, dir := range []string{empty, t.TempDir(), filepath.Join(t.TempDir(), fixture.AbsentName)} {
		// Report a folder read as a project with something in it
		if got := lookAt(t, dir); got != (portable.State{}) {
			t.Errorf("the look at %s found %+v, want nothing", dir, got)
		}
	}
}

// An answer of another form is turned away.
func TestReadStateTurnsAwayAnotherForm(t *testing.T) {
	// Report an answer that reads
	if got, err := portable.ReadState(fixture.Message); err == nil {
		t.Errorf("ReadState(%q) = %+v, want it turned away", fixture.Message, got)
	}
}

// aFile writes a file git has yet to know.
func aFile(t *testing.T, dir string) {
	t.Helper()
	// Stop when the file stays unwritten
	if err := os.WriteFile(filepath.Join(dir, "new"), []byte(fixture.Message), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
}

// lookAt runs the look at a folder the way the cage does and reads its answer.
func lookAt(t *testing.T, dir string) portable.State {
	t.Helper()
	line := portable.Look(dir)
	out, err := exec.CommandContext(t.Context(), line[0], line[1:]...).Output() //nolint:gosec // the test runs the look it covers
	// Stop when the look fails
	if err != nil {
		t.Fatalf("look at %s = %v", dir, err)
	}
	s, err := portable.ReadState(string(out))
	// Stop when the answer fails to read
	if err != nil {
		t.Fatalf("ReadState(%q) = %v", out, err)
	}
	return s
}

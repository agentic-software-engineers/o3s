package job_test

import (
	"archive/tar"
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/plumbing/format/pktline"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/job"
)

// commitFiles makes a repository in the project's folder of a folder of copies of its own, with one commit of the files,
// and hands back the project's folder and the commit. A file whose name ends in .sh is executable.
func commitFiles(t *testing.T, files map[string]string) (string, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), filepath.FromSlash(fixture.Project))
	repo, err := git.PlainInit(dir, false)
	// Stop when the repository stays unmade
	if err != nil {
		t.Fatalf("Setup: PlainInit = %v", err)
	}
	wt, _ := repo.Worktree()
	// Write and stage every file
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		mode := os.FileMode(0o644)
		// Mark a script as executable
		if strings.HasSuffix(name, ".sh") {
			mode = 0o755
		}
		_ = os.MkdirAll(filepath.Dir(path), 0o750)
		// Stop when a file stays unwritten
		if err := os.WriteFile(path, []byte(content), mode); err != nil {
			t.Fatalf("Setup: WriteFile = %v", err)
		}
		// Stop when a file stays unstaged
		if _, err := wt.Add(name); err != nil {
			t.Fatalf("Setup: Add(%s) = %v", name, err)
		}
	}
	sig := &object.Signature{Name: fixture.CageUser, When: time.Unix(0, 0)}
	h, err := wt.Commit(fixture.Job, &git.CommitOptions{Author: sig, Committer: sig})
	// Stop when the commit stays unmade
	if err != nil {
		t.Fatalf("Setup: Commit = %v", err)
	}
	return dir, h.String()
}

// bundleOf writes a git bundle of every object of the repository in the folder, naming the commit under the branch.
func bundleOf(t *testing.T, dir, commit string) []byte {
	t.Helper()
	repo, err := git.PlainOpen(dir)
	// Stop when the repository fails to open
	if err != nil {
		t.Fatalf("Setup: PlainOpen = %v", err)
	}
	var hashes []plumbing.Hash
	iter, _ := repo.Storer.IterEncodedObjects(plumbing.AnyObject)
	_ = iter.ForEach(func(o plumbing.EncodedObject) error {
		hashes = append(hashes, o.Hash())
		return nil
	})
	var b bytes.Buffer
	b.WriteString("# v2 git bundle\n" + commit + " " + fixture.Branch + "\n\n")
	// Stop when the pack stays unwritten
	if _, err := packfile.NewEncoder(&b, repo.Storer, false).Encode(hashes, 10); err != nil {
		t.Fatalf("Setup: Encode = %v", err)
	}
	return b.Bytes()
}

// The files of a commit whose paths match the glob come back by their paths, at any depth, and no others.
func TestReposHandsBackTheFilesTheGlobMatches(t *testing.T) {
	dir, commit := commitFiles(t, map[string]string{fixture.LockFile: fixture.Job, "tool.lock": fixture.OtherJob, fixture.EncryptedState: fixture.PlanStep})

	got, err := job.Git{}.Files(t.Context(), sourceOf(t, dir, commit), fixture.LockGlob)

	want := map[string][]byte{fixture.LockFile: []byte(fixture.Job), "tool.lock": []byte(fixture.OtherJob)}
	// Require every lock file and nothing else
	if diff := cmp.Diff(want, got); err != nil || diff != "" {
		t.Errorf("Files(%s) = %v, diff (-want +got):\n%s", fixture.LockGlob, err, diff)
	}
}

// The tree of a commit comes as a tar stream of every file below the prefix, each with its content and its mode.
func TestReposArchivesTheTreeBelowThePrefix(t *testing.T) {
	dir, commit := commitFiles(t, map[string]string{fixture.LockFile: fixture.Job, "run.sh": fixture.PlanStep})
	var out bytes.Buffer

	err := job.Git{}.Archive(t.Context(), sourceOf(t, dir, commit), "src/", &out)

	got := map[string]string{}
	tr := tar.NewReader(&out)
	// Read every entry of the stream
	for {
		h, err := tr.Next()
		// Stop at the stream's end
		if err != nil {
			break
		}
		data, _ := io.ReadAll(tr)
		got[h.Name] = string(data) + " " + h.FileInfo().Mode().String()
	}
	want := map[string]string{"src/" + fixture.LockFile: fixture.Job + " -rw-r--r--", "src/run.sh": fixture.PlanStep + " -rwxr-xr-x"}
	// Require every file below the prefix with its content and mode
	if diff := cmp.Diff(want, got); err != nil || diff != "" {
		t.Errorf("Archive = %v, diff (-want +got):\n%s", err, diff)
	}
}

// A bundle's objects land in a new copy, which then reads the commit its ref names.
func TestReposStoresABundleInANewCopy(t *testing.T) {
	dir, commit := commitFiles(t, map[string]string{fixture.LockFile: fixture.Job})
	copyDir := filepath.Join(t.TempDir(), filepath.FromSlash(fixture.Project))

	refs, err := job.Git{}.Unbundle(t.Context(), copyDir, bytes.NewReader(bundleOf(t, dir, commit)), fixture.BundleBound)

	files, readErr := job.Git{}.Files(t.Context(), sourceOf(t, copyDir, commit), fixture.LockFile)
	// Require the bundle's ref and its commit's files in the copy
	if err != nil || refs[fixture.Branch] != commit || readErr != nil || string(files[fixture.LockFile]) != fixture.Job {
		t.Errorf("Unbundle = %v, %v, then Files = %q, %v, want %s at %s and its file", refs, err, files, readErr, fixture.Branch, commit)
	}
}

// Input that lacks a bundle's header is turned away, and the copy is left unmade.
func TestReposTurnsAwayInputThatIsNoBundle(t *testing.T) {
	copyDir := filepath.Join(t.TempDir(), filepath.FromSlash(fixture.Project))

	_, err := job.Git{}.Unbundle(t.Context(), copyDir, strings.NewReader(fixture.Job+"\n"), fixture.BundleBound)

	_, statErr := os.Stat(copyDir)
	// Require a failure and no copy
	if !errors.Is(err, job.ErrBundle) || !os.IsNotExist(statErr) {
		t.Errorf("Unbundle = %v, copy %v, want %v and no copy", err, statErr, job.ErrBundle)
	}
}

// A bundle that needs commits the copy lacks is turned away.
func TestReposTurnsAwayABundleThatNeedsCommitsTheCopyLacks(t *testing.T) {
	copyDir := filepath.Join(t.TempDir(), filepath.FromSlash(fixture.Project))
	header := "# v2 git bundle\n-" + fixture.Commit + "\n" + fixture.Commit + " " + fixture.Branch + "\n\n"

	_, err := job.Git{}.Unbundle(t.Context(), copyDir, strings.NewReader(header), fixture.BundleBound)

	// Require a failure that names the missing commit
	if !errors.Is(err, job.ErrBundle) || !strings.Contains(err.Error(), fixture.Commit) {
		t.Errorf("Unbundle = %v, want %v naming %s", err, job.ErrBundle, fixture.Commit)
	}
}

// A remote's refs come back with their commits, the credential presented to the remote.
func TestReposListsARemotesRefsWithTheCredential(t *testing.T) {
	var auth string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/x-git-upload-pack-advertisement")
		enc := pktline.NewEncoder(w)
		_ = enc.EncodeString("# service=git-upload-pack\n")
		_ = enc.Flush()
		_ = enc.EncodeString(fixture.Commit + " HEAD\x00symref=HEAD:" + fixture.Branch + "\n")
		_ = enc.EncodeString(fixture.Commit + " " + fixture.Branch + "\n")
		_ = enc.Flush()
	}))
	defer srv.Close()
	cred := &job.Credential{Username: fixture.HelperUser, Password: fixture.TokenValue}

	client := srv.Client()
	var sent int
	client.Transport = counting{next: client.Transport, sent: &sent}

	refs, err := job.Git{HTTP: client}.RemoteRefs(t.Context(), srv.URL+"/repo.git", cred)

	want := "Basic " + base64.StdEncoding.EncodeToString([]byte(fixture.HelperUser+":"+fixture.TokenValue))
	// Require the branch at its commit, the credential at the remote, and every request through the client given
	if err != nil || refs[fixture.Branch] != fixture.Commit || auth != want || sent == 0 {
		t.Errorf("RemoteRefs = %v, %v with Authorization %q over %d requests of the client, want %s at %s and %q", slices.Sorted(maps.Keys(refs)), err, auth, sent, fixture.Branch, fixture.Commit, want)
	}
}

// counting hands each request to the next round tripper and counts it.
type counting struct {
	next http.RoundTripper
	sent *int
}

// RoundTrip counts the request and hands it on.
func (c counting) RoundTrip(r *http.Request) (*http.Response, error) {
	*c.sent++
	return c.next.RoundTrip(r)
}

// A remote's refs come through the client the caller gives alone.
func TestReposTurnsAwayARemoteWithoutAClient(t *testing.T) {
	var asked bool
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked = true }))
	defer srv.Close()

	_, err := job.Git{}.RemoteRefs(t.Context(), srv.URL+"/repo.git", nil)

	// Require a failure before the remote hears anything
	if !errors.Is(err, job.ErrRemote) || asked {
		t.Errorf("RemoteRefs without a client = %v, remote asked %v, want %v and no request", err, asked, job.ErrRemote)
	}
}

// bound sets a bound for the test, and puts it back once the test ends.
func bound(t *testing.T, at *int64, n int64) {
	t.Helper()
	was := *at
	*at = n
	t.Cleanup(func() { *at = was })
}

// The reader bounds a bundle at 1 GiB, each file it hands back at 1 MiB, and a checkout at 4 GiB in all.
func TestReposBoundsABundleAFileAndACheckout(t *testing.T) {
	// Require the bounds of the cage's input
	if *job.MaxBundle != 1<<30 || *job.MaxFile != 1<<20 || *job.MaxCheckout != 4<<30 {
		t.Errorf("bounds %d, %d and %d, want 1 GiB, 1 MiB and 4 GiB", *job.MaxBundle, *job.MaxFile, *job.MaxCheckout)
	}
}

// A checkout whose files add up past its bound is turned away, as a small pack of deltas can expand far past it.
func TestReposTurnsAwayACheckoutLargerThanItsBound(t *testing.T) {
	dir, commit := commitFiles(t, map[string]string{fixture.LockFile: fixture.Job, fixture.EncryptedState: fixture.OtherJob})
	bound(t, job.MaxCheckout, int64(len(fixture.Job)+len(fixture.OtherJob)-1))

	err := job.Git{}.Archive(t.Context(), sourceOf(t, dir, commit), "src/", io.Discard)

	// Require the checkout turned away
	if !errors.Is(err, job.ErrTooLarge) {
		t.Errorf("Archive = %v, want %v", err, job.ErrTooLarge)
	}
}

// A bundle larger than its bound is turned away, and the copy is left unmade.
func TestReposTurnsAwayABundleLargerThanItsBound(t *testing.T) {
	dir, commit := commitFiles(t, map[string]string{fixture.LockFile: fixture.Job})
	data := bundleOf(t, dir, commit)
	copyDir := filepath.Join(t.TempDir(), filepath.FromSlash(fixture.Project))

	_, err := job.Git{}.Unbundle(t.Context(), copyDir, bytes.NewReader(data), int64(len(data)-1))

	_, statErr := os.Stat(copyDir)
	// Require the bundle turned away and no copy left
	if !errors.Is(err, job.ErrTooLarge) || !os.IsNotExist(statErr) {
		t.Errorf("Unbundle = %v, copy %v, want %v and no copy", err, statErr, job.ErrTooLarge)
	}
}

// A file larger than its bound is turned away by its path.
func TestReposTurnsAwayAFileLargerThanItsBound(t *testing.T) {
	dir, commit := commitFiles(t, map[string]string{fixture.LockFile: fixture.Job})
	bound(t, job.MaxFile, int64(len(fixture.Job)-1))

	_, err := job.Git{}.Files(t.Context(), sourceOf(t, dir, commit), fixture.LockFile)

	// Require the file turned away by its path
	if !errors.Is(err, job.ErrTooLarge) || !strings.Contains(err.Error(), fixture.LockFile) {
		t.Errorf("Files = %v, want %v naming %s", err, job.ErrTooLarge, fixture.LockFile)
	}
}

// A remote over plain HTTP is turned away even without a credential, as a remote speaks HTTPS alone.
func TestReposTurnsAwayAPlainHTTPRemote(t *testing.T) {
	var asked bool
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked = true }))
	defer srv.Close()

	_, err := job.Git{HTTP: srv.Client()}.RemoteRefs(t.Context(), srv.URL+"/repo.git", nil)

	// Require a failure before the remote hears anything
	if !errors.Is(err, job.ErrRemote) || asked {
		t.Errorf("RemoteRefs over http = %v, remote asked %v, want %v and no request", err, asked, job.ErrRemote)
	}
}

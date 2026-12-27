package providers_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/job"
	"github.com/agentic-software-engineers/o3s/internal/job/providers"
)

// pair is a cache with a source for each of two versions of the provider, and the package each version comes in.
type pair struct {
	c          *providers.Cache
	r          *registry
	src, other job.Source
	pkg        []byte
}

// twoVersions readies a cache whose registry serves two versions of the provider, with a commit pinning each.
func twoVersions(t *testing.T) pair {
	t.Helper()
	pkg, otherPkg := pack(t, fixture.Message), pack(t, fixture.Reply)
	r := newRegistry(t, map[string][]byte{
		fileName(fixture.ProviderVersion):      pkg,
		fileName(fixture.OtherProviderVersion): otherPkg,
	})
	c, _, src := setup(t, r, map[string][]byte{fixture.ProviderLockFile: lockFile(fixture.ProviderVersion, "zh:"+sum(pkg))}, registryHost())
	other := commitFiles(t, map[string][]byte{fixture.ProviderLockFile: lockFile(fixture.OtherProviderVersion, "zh:"+sum(otherPkg))})
	return pair{c: c, r: r, src: src, other: other, pkg: pkg}
}

// mirror readies the mirror of the source, and hands back its folder with its release.
func mirror(t *testing.T, c *providers.Cache, src job.Source) (string, func()) {
	t.Helper()
	dir, release, err := c.Mirror(t.Context(), src, aJob())
	// Stop when the mirror fails
	if err != nil {
		t.Fatalf("Setup: Mirror = %v", err)
	}
	return dir, release
}

// cacheOf is the cache's folder that holds the mirror's folder.
func cacheOf(mirrorDir string) string {
	return filepath.Dir(filepath.Dir(mirrorDir))
}

// packageOf is the folder the cache keeps the package in.
func packageOf(cache string, pkg []byte) string {
	return filepath.Join(cache, "packages", sum(pkg))
}

// age dates each path that exists back past the window the cache keeps an unused entry for.
func age(t *testing.T, paths ...string) {
	t.Helper()
	past := time.Now().Add(-providers.KeepFor - time.Hour)
	// Date each path back
	for _, p := range paths {
		err := os.Chtimes(p, past, past)
		// Stop when a path that exists keeps its time
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("Setup: Chtimes = %v", err)
		}
	}
}

// gone reports whether the path has left the cache.
func gone(p string) bool {
	_, err := os.Stat(p)
	return errors.Is(err, fs.ErrNotExist)
}

// A mirror no job used within the window leaves the cache once a job releases its own.
func TestReleaseRemovesAMirrorUnusedPastTheWindow(t *testing.T) {
	p := twoVersions(t)
	dir, release := mirror(t, p.c, p.src)
	release()
	age(t, dir, filepath.Join(cacheOf(dir), providers.Marker))
	_, next := mirror(t, p.c, p.other)

	next()

	// Require the unused mirror gone
	if !gone(dir) {
		t.Errorf("mirror %s stays, want it removed", dir)
	}
}

// A package no job used within the window leaves the cache along with the mirrors that held it.
func TestReleaseRemovesAPackageUnusedPastTheWindow(t *testing.T) {
	p := twoVersions(t)
	dir, release := mirror(t, p.c, p.src)
	release()
	pkg := packageOf(cacheOf(dir), p.pkg)
	age(t, dir, pkg, filepath.Join(cacheOf(dir), providers.Marker))
	_, next := mirror(t, p.c, p.other)

	next()

	// Require the unused package gone
	if !gone(pkg) {
		t.Errorf("package %s stays, want it removed", pkg)
	}
}

// A mirror a job used within the window stays for the next job.
func TestReleaseKeepsAMirrorUsedWithinTheWindow(t *testing.T) {
	p := twoVersions(t)
	dir, release := mirror(t, p.c, p.src)
	release()
	age(t, filepath.Join(cacheOf(dir), providers.Marker))
	_, next := mirror(t, p.c, p.other)

	next()

	// Require the recent mirror in place
	if gone(dir) {
		t.Errorf("mirror %s removed, want it kept", dir)
	}
}

// The mirror of a job that still runs stays whole, however long ago the job began.
func TestReleaseKeepsTheMirrorOfARunningJob(t *testing.T) {
	p := twoVersions(t)
	dir, _ := mirror(t, p.c, p.src)
	age(t, dir, packageOf(cacheOf(dir), p.pkg), filepath.Join(cacheOf(dir), providers.Marker))
	_, next := mirror(t, p.c, p.other)

	next()

	_, err := mirrored(dir, fixture.ProviderVersion)
	// Require the running job's package in its mirror
	if err != nil {
		t.Errorf("mirrored = %v, want the running job's package in place", err)
	}
}

// The cache prunes at most once an interval, so a release soon after a prune leaves every entry in place.
func TestReleasePrunesAtMostOnceAnInterval(t *testing.T) {
	p := twoVersions(t)
	dir, release := mirror(t, p.c, p.src)
	release()
	age(t, dir)
	_, next := mirror(t, p.c, p.other)

	next()

	// Require the mirror in place until the next interval
	if gone(dir) {
		t.Errorf("mirror %s removed, want it kept until the next interval", dir)
	}
}

// A job that takes a mirror from the cache renews it, so the window counts from its last use.
func TestMirrorRenewsTheMirrorItTakes(t *testing.T) {
	p := twoVersions(t)
	dir, release := mirror(t, p.c, p.src)
	release()
	age(t, dir)
	before := time.Now().Add(-time.Minute)

	_, again := mirror(t, p.c, p.src)
	defer again()

	info, err := os.Stat(dir)
	// Require the mirror dated at its last use
	if err != nil || info.ModTime().Before(before) {
		t.Errorf("Stat = %v, want the mirror dated after %v", err, before)
	}
}

// A release while another job readies its mirror leaves every entry in place, and the prune waits for a later release.
func TestReleaseKeepsEveryEntryWhileAJobReadiesItsMirror(t *testing.T) {
	p := twoVersions(t)
	dir, release := mirror(t, p.c, p.src)
	release()
	age(t, dir, filepath.Join(cacheOf(dir), providers.Marker))
	p.r.arrived, p.r.proceed = make(chan struct{}), make(chan struct{})
	readied := make(chan error, 1)
	go func() {
		_, _, err := p.c.Mirror(t.Context(), p.other, aJob())
		readied <- err
	}()
	<-p.r.arrived
	_, next := mirror(t, p.c, commitFiles(t, nil))

	next()

	kept := !gone(dir)
	close(p.r.proceed)
	// Require the unused mirror in place while the other job readies its own
	if err := <-readied; err != nil || !kept {
		t.Errorf("Mirror = %v, mirror kept %v, want nil and the mirror in place", err, kept)
	}
}

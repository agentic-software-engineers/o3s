// Package providers fills a host job's providers from a cache on the host: it downloads each package the lock file of
// the job's folder pins through the provider registry protocol and o3s's proxy, from the job's provider hosts,
// verifies it against the lock file's hashes, keeps it by its checksum, and offers the job a read-only filesystem
// mirror with a CLI config that names that mirror as the one way to install, so the job reaches no registry. The cache
// dates each mirror and package at every use, and drops the ones no job used within a window, so it stays bounded.
package providers

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/mod/sumdb/dirhash"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/job"
	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// lockName is the name of the provider lock file in the folder a job's steps run in.
const lockName = ".terraform.lock.hcl"

// The folders of the cache on the host.
const (
	// packagesDir holds each verified package in a folder named after its zip checksum.
	packagesDir = "packages"
	// mirrorsDir holds each laid out mirror in a folder named after the packages it holds.
	mirrorsDir = "mirrors"
)

// mirrorDir is the folder inside a mirror's folder that holds the packages in the packed layout.
const mirrorDir = "mirror"

// errMismatch reports a package that matches none of the hashes its lock file names.
var errMismatch = errors.New("matches none of the lock file's hashes")

// ErrOutsideTheJob marks a registry or a download on a host outside the job's provider hosts.
var ErrOutsideTheJob = errors.New("outside the job's provider hosts")

// Options are what the cache works with.
type Options struct {
	// Dir is the folder on the host the cache keeps its packages and mirrors in.
	Dir string
	// Transport offers a mirror's folder read-only on the job's Docker.
	Transport job.Transport
	// Repos reads the lock file of the approved commit.
	Repos job.Repos
	// Proxy takes each connection to a registry or a download, and lets through only the hosts its allowlist holds, each
	// request held to the job's provider hosts before it reaches the proxy.
	Proxy relay.Handler
	// Roots are the CAs a registry's certificate is trusted by, and the system's when it is left empty.
	Roots *x509.CertPool
	// Platform is the operating system and architecture the job's providers run on, as os_arch, and Linux on this
	// machine's architecture when it is left empty.
	Platform string
}

// The pruning of the cache.
const (
	// keepFor is how long the cache keeps a mirror or a package no job uses, a span that covers nearly every reuse.
	keepFor = 5 * 24 * time.Hour
	// pruneEvery is how often the cache looks for entries to drop.
	pruneEvery = 24 * time.Hour
	// pruneMarker is the file in the cache's folder whose time dates the last prune.
	pruneMarker = "pruned"
	// prunedPattern names the folder an entry moves into on its way out of the cache.
	prunedPattern = ".pruned-*"
)

// Cache readies the providers a job's lock file pins, from packages on the host verified against that lock file.
type Cache struct {
	o Options
	// mu lets many jobs ready their mirrors at once and a prune run alone, so a prune never sees an entry mid-way.
	mu sync.RWMutex
	// heldMu guards held.
	heldMu sync.Mutex
	// held counts the jobs that hold each mirror and package, by its path below the cache's folder.
	held map[string]int
}

// The cache is what a job's providers come from.
var _ job.Providers = (*Cache)(nil)

// New makes a cache with the options.
func New(o Options) *Cache {
	// Run providers on Linux on this machine's architecture when no platform is given
	if o.Platform == "" {
		o.Platform = "linux_" + runtime.GOARCH
	}
	return &Cache{o: o, held: map[string]int{}}
}

// Mirror readies the providers the lock file of the job's folder in the source pins, fetched from the job's provider
// hosts alone, and hands back the folder on the job's Docker that holds them as a read-only mirror with the CLI config that
// points the tools at it. The job holds the mirror and its packages until it calls the release, which then prunes the
// cache.
func (c *Cache) Mirror(ctx context.Context, src job.Source, j config.Job) (string, func(), error) {
	dir, entries, err := c.hold(ctx, src, j)
	// Hand back providers that fail to ready
	if err != nil {
		return "", nil, err
	}
	release := sync.OnceFunc(func() {
		c.let(entries)
		c.prune()
	})
	shared, err := c.o.Transport.Share(ctx, dir)
	// Let go of a mirror the transport fails to offer
	if err != nil {
		release()
		return "", nil, err
	}
	return shared, release, nil
}

// hold readies the mirror of the job's lock file, holds it and its packages for the job, and dates them at this use,
// all while no prune runs. It hands back the mirror's folder and the entries the job holds.
func (c *Cache) hold(ctx context.Context, src job.Source, j config.Job) (string, []string, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	name := path.Join(j.Dir, lockName)
	files, err := c.o.Repos.Files(ctx, src, name)
	// Hand back a lock file that fails to read
	if err != nil {
		return "", nil, err
	}
	var locks []lock
	// Read the lock file of the job's folder alone, where the checkout holds one
	if data, ok := files[name]; ok {
		locks, err = parseLock(name, data)
		// Hand back a lock file that fails to parse
		if err != nil {
			return "", nil, err
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	reg := newRegistries(ctx, c.o.Proxy, c.o.Roots, j.ProviderAllowlist())
	defer reg.close()
	var packages []held
	// Ready each provider version, verified against the lock file's entry
	for _, l := range locks {
		h, err := c.ready(ctx, reg, l)
		// Hand back a package that fails to arrive or to verify
		if err != nil {
			return "", nil, err
		}
		packages = append(packages, h)
	}
	dir, err := c.layout(packages)
	// Hand back a mirror that fails to lay out
	if err != nil {
		return "", nil, err
	}
	entries := []string{filepath.Join(mirrorsDir, filepath.Base(dir))}
	// Name the folder of each package the mirror holds
	for _, p := range packages {
		entries = append(entries, filepath.Join(packagesDir, p.sum))
	}
	c.take(entries)
	// Let go of entries that keep their old date, which a prune would drop too early
	if err := c.renew(entries); err != nil {
		c.let(entries)
		return "", nil, err
	}
	return dir, entries, nil
}

// take counts one more job that holds each entry.
func (c *Cache) take(entries []string) {
	c.heldMu.Lock()
	defer c.heldMu.Unlock()
	// Count the job once for each entry
	for _, e := range entries {
		c.held[e]++
	}
}

// let counts one job less that holds each entry.
func (c *Cache) let(entries []string) {
	c.heldMu.Lock()
	defer c.heldMu.Unlock()
	// Drop the job from each entry, and the entry from the count once no job holds it
	for _, e := range entries {
		c.held[e]--
		// Forget an entry no job holds
		if c.held[e] <= 0 {
			delete(c.held, e)
		}
	}
}

// holds reports whether a job holds the entry.
func (c *Cache) holds(entry string) bool {
	c.heldMu.Lock()
	defer c.heldMu.Unlock()
	return c.held[entry] > 0
}

// renew dates each entry at this use, so the window it stays for counts from now. A mirror and its packages share
// that date, so a package outlasts every mirror that holds it.
func (c *Cache) renew(entries []string) error {
	now := time.Now()
	// Date each entry at this use
	for _, e := range entries {
		// Hand back an entry that keeps its old date
		if err := os.Chtimes(filepath.Join(c.o.Dir, e), now, now); err != nil {
			return err
		}
	}
	return nil
}

// prune drops every mirror and package no job holds and no job used within the window, at most once an interval and
// only while no job readies its mirror. A prune is best effort, and what it leaves the next one drops.
func (c *Cache) prune() {
	// Leave the prune to a later release while a job readies its mirror
	if !c.mu.TryLock() {
		return
	}
	defer c.mu.Unlock()
	now := time.Now()
	marker := filepath.Join(c.o.Dir, pruneMarker)
	// Leave the cache as it is within an interval of the last prune
	if info, err := os.Stat(marker); err == nil && since(now, info.ModTime()) < pruneEvery {
		return
	}
	// Drop the mirrors first and their packages after, both by the same date
	for _, kind := range []string{mirrorsDir, packagesDir} {
		// Leave the marker where a kind fails to prune, so the next release tries again
		if err := c.drop(kind, now.Add(-keepFor)); err != nil {
			return
		}
	}
	// Date the prune once the marker takes the write
	if err := os.WriteFile(marker, nil, 0o600); err == nil {
		_ = os.Chtimes(marker, now, now)
	}
}

// since is how long ago the time lies, and a whole interval where a clock set back puts it ahead of now.
func since(now, t time.Time) time.Duration {
	// Count a time ahead of now as a whole interval ago
	if t.After(now) {
		return pruneEvery
	}
	return now.Sub(t)
}

// drop removes every entry of a kind that no job holds and that was last used before the cutoff, together with what
// an earlier job or prune left half done.
func (c *Cache) drop(kind string, cutoff time.Time) error {
	root := filepath.Join(c.o.Dir, kind)
	entries, err := os.ReadDir(root)
	// Take a cache that holds none of the kind as pruned
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	// Hand back a folder that fails to read
	if err != nil {
		return err
	}
	var errs []error
	// Remove each entry past the window that no job holds
	for _, e := range entries {
		info, err := e.Info()
		// Keep an entry that left meanwhile, one a job holds, and one used within the window
		if err != nil || c.holds(filepath.Join(kind, e.Name())) || !info.ModTime().Before(cutoff) {
			continue
		}
		errs = append(errs, remove(root, e.Name()))
	}
	return errors.Join(errs...)
}

// remove moves an entry out of its place in one step and then deletes it, so no job ever finds it half removed.
func remove(root, name string) error {
	out, err := os.MkdirTemp(root, prunedPattern)
	// Hand back a folder that refuses the way out
	if err != nil {
		return err
	}
	// Hand back an entry that refuses to move, after clearing the way out
	if err := os.Rename(filepath.Join(root, name), filepath.Join(out, name)); err != nil {
		return errors.Join(err, os.Remove(out))
	}
	return os.RemoveAll(out)
}

// held is a verified package in the cache, with where it belongs in a mirror.
type held struct {
	// rel is the package's path in the mirror, in the packed layout, slash-separated.
	rel string
	// path is where the package lies in the cache.
	path string
	// sum is the package's zip checksum, in hex.
	sum string
}

// fileName is the name a package takes in the packed layout of a filesystem mirror.
func fileName(l lock, platform string) string {
	return "terraform-provider-" + l.kind + "_" + l.version + "_" + platform + ".zip"
}

// ready hands back the package of a provider version from the cache, downloading and verifying it where the cache
// lacks it, so it matches the lock file's entry.
func (c *Cache) ready(ctx context.Context, reg *registries, l lock) (held, error) {
	name := fileName(l, c.o.Platform)
	rel := path.Join(l.host, l.namespace, l.kind, name)
	// Take a package the cache holds by a zip checksum the lock file names. The host owns the cache's folder and keeps
	// each package there only once it matches that checksum, so the package stands verified as it lies.
	for _, sum := range l.zips {
		p := filepath.Join(c.o.Dir, packagesDir, sum, name)
		// Take the package the cache holds by this checksum
		if _, err := os.Stat(p); err == nil {
			return held{rel: rel, path: p, sum: sum}, nil
		}
	}
	d, err := reg.describe(ctx, l, c.o.Platform)
	// Hand back a package the registry fails to describe
	if err != nil {
		return held{}, err
	}
	// Turn away a package the lock file rules out before it downloads
	if !slices.Contains(l.zips, d.Sum) && len(l.contents) == 0 {
		return held{}, fmt.Errorf("provider %s %s for %s: zh:%s %w", l.addr(), l.version, c.o.Platform, d.Sum, errMismatch)
	}
	cached := filepath.Join(c.o.Dir, packagesDir, d.Sum, name)
	// Take a package the cache holds by the registry's checksum, as a lock file with content hashes alone finds it
	if _, err := os.Stat(cached); err == nil && l.matches(cached, d.Sum) == nil {
		return held{rel: rel, path: cached, sum: d.Sum}, nil
	}
	p, err := c.store(ctx, reg, l, d, name)
	// Hand back a package that fails to arrive or to verify
	if err != nil {
		return held{}, fmt.Errorf("provider %s %s for %s: %w", l.addr(), l.version, c.o.Platform, err)
	}
	return held{rel: rel, path: p, sum: d.Sum}, nil
}

// store downloads a package, checks it against the registry's checksum and the lock file's entry, and keeps it in the
// cache under its checksum.
func (c *Cache) store(ctx context.Context, reg *registries, l lock, d download, name string) (string, error) {
	root := filepath.Join(c.o.Dir, packagesDir)
	// Hand back a cache that refuses its packages' folder
	if err := os.MkdirAll(root, 0o755); err != nil { //nolint:gosec // the job's Docker reads the cache through the mirror
		return "", err
	}
	tmp, sum, err := reg.fetch(ctx, d.URL, root)
	// Hand back a download that fails
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp)
	// Turn away a download that differs from the registry's checksum
	if sum != d.Sum {
		return "", fmt.Errorf("download zh:%s differs from the registry's zh:%s", sum, d.Sum)
	}
	// Turn away a download that matches no hash of the entry
	if err := l.matches(tmp, sum); err != nil {
		return "", err
	}
	// Hand back a package that refuses to turn read-only
	if err := os.Chmod(tmp, 0o444); err != nil { //nolint:gosec // the job's Docker reads the package through the mirror
		return "", err
	}
	dir := filepath.Join(root, sum)
	// Hand back a cache that refuses the package's folder
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // the job's Docker reads the cache through the mirror
		return "", err
	}
	p := filepath.Join(dir, name)
	return p, os.Rename(tmp, p)
}

// matches reports a package at the path that the entry names by neither its zip checksum nor its content hash.
func (l lock) matches(p, sum string) error {
	// Take a package the entry names by its zip checksum
	if slices.Contains(l.zips, sum) {
		return nil
	}
	// Report a package the entry names by no content hash to try instead
	if len(l.contents) == 0 {
		return fmt.Errorf("zh:%s %w", sum, errMismatch)
	}
	content, err := dirhash.HashZip(p, dirhash.Hash1)
	// Hand back a package that fails to read as a zip archive
	if err != nil {
		return err
	}
	// Report a package the content hash fails too
	if !slices.Contains(l.contents, content) {
		return fmt.Errorf("zh:%s %w", sum, errMismatch)
	}
	return nil
}

// layout lays the packages out as a filesystem mirror in the packed layout, beside the CLI config that names it, in a
// folder named after the packages it holds, and hands back that folder.
func (c *Cache) layout(packages []held) (string, error) {
	root := filepath.Join(c.o.Dir, mirrorsDir)
	dir := filepath.Join(root, mirrorKey(packages))
	// Take a mirror laid out before
	if _, err := os.Stat(dir); err == nil {
		return dir, nil
	}
	// Hand back a cache that refuses the mirrors' folder
	if err := os.MkdirAll(root, 0o755); err != nil { //nolint:gosec // the job's Docker reads the mirror
		return "", err
	}
	tmp, err := os.MkdirTemp(root, ".mirror-*")
	// Hand back a folder that refuses a new mirror
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	// Hand back a mirror that fails to fill
	if err := fill(tmp, packages); err != nil {
		return "", err
	}
	// Take a mirror another job laid out meanwhile, or hand back a rename that fails otherwise
	if err := os.Rename(tmp, dir); err != nil {
		// Take the mirror in place
		if _, statErr := os.Stat(dir); statErr == nil {
			return dir, nil
		}
		return "", err
	}
	return dir, nil
}

// fill writes the CLI config into the folder and the packages below its mirror folder.
func fill(dir string, packages []held) error {
	// Open the folder to the job's Docker, which reads it as another user
	if err := os.Chmod(dir, 0o755); err != nil { //nolint:gosec // the job's Docker reads the mirror
		return err
	}
	// Hand back a mirror folder that fails to appear
	if err := os.Mkdir(filepath.Join(dir, mirrorDir), 0o755); err != nil { //nolint:gosec // the job's Docker reads the mirror
		return err
	}
	// Place each package in the packed layout
	for _, p := range packages {
		dst := filepath.Join(dir, mirrorDir, filepath.FromSlash(p.rel))
		// Hand back a provider folder that fails to appear
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil { //nolint:gosec // the job's Docker reads the mirror
			return err
		}
		// Hand back a package that fails to land
		if err := place(p.path, dst); err != nil {
			return err
		}
	}
	return os.WriteFile(filepath.Join(dir, job.ProvidersConfig), []byte(cliConfig()), 0o444) //nolint:gosec // the job reads its CLI config
}

// cliConfig is the CLI config that installs every provider from the mirror alone, with no direct installation.
func cliConfig() string {
	return "provider_installation {\n  filesystem_mirror {\n    path = \"" + path.Join(job.ProvidersDir, mirrorDir) + "\"\n  }\n}\n"
}

// place links a cached package into a mirror, and copies it where the folders lie apart.
func place(src, dst string) error {
	// Take the link where the file system allows one
	if err := os.Link(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	// Hand back a package that fails to open
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o444) //nolint:gosec // the job's Docker reads the package
	// Hand back a mirror that refuses the copy
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

// mirrorKey names a mirror after its CLI config and the packages it holds, so the same mirror serves every job alike.
func mirrorKey(packages []held) string {
	lines := []string{cliConfig()}
	// Name each package by its place and checksum
	for _, p := range packages {
		lines = append(lines, p.rel+" "+p.sum)
	}
	slices.Sort(lines)
	h := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(h[:])
}

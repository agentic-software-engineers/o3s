// Package providers fills a host job's providers from a cache on the host: it downloads each package the lock file of
// the job's folder pins through the provider registry protocol and o3s's proxy, from the job's provider hosts,
// verifies it against the lock file's hashes, keeps it by its checksum, and offers the job a read-only filesystem
// mirror with a CLI config that names that mirror as the one way to install, so the job reaches no registry.
package providers

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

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

// Cache readies the providers a job's lock file pins, from packages on the host verified against that lock file.
type Cache struct {
	o Options
}

// The cache is what a job's providers come from.
var _ job.Providers = (*Cache)(nil)

// New makes a cache with the options.
func New(o Options) *Cache {
	// Run providers on Linux on this machine's architecture when no platform is given
	if o.Platform == "" {
		o.Platform = "linux_" + runtime.GOARCH
	}
	return &Cache{o: o}
}

// Mirror readies the providers the lock file of the job's folder in the source pins, fetched from the job's provider
// hosts alone, and hands back the folder on the job's Docker that holds them as a read-only mirror with the CLI config that
// points the tools at it.
func (c *Cache) Mirror(ctx context.Context, src job.Source, j config.Job) (string, error) {
	name := path.Join(j.Dir, lockName)
	files, err := c.o.Repos.Files(ctx, src, name)
	// Hand back a lock file that fails to read
	if err != nil {
		return "", err
	}
	mine := map[string][]byte{}
	// Take the lock file of the job's folder alone, where the checkout holds one
	if data, ok := files[name]; ok {
		mine[name] = data
	}
	locks, err := readLocks(mine)
	// Hand back a lock file that fails to parse
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	reg := newRegistries(ctx, c.o.Proxy, c.o.Roots, j.ProviderAllowlist())
	defer reg.close()
	var held []held
	// Ready each provider version, verified against every lock file that pins it
	for _, group := range byVersion(locks) {
		h, err := c.ready(ctx, reg, group)
		// Hand back a package that fails to arrive or to verify
		if err != nil {
			return "", err
		}
		held = append(held, h)
	}
	dir, err := c.layout(held)
	// Hand back a mirror that fails to lay out
	if err != nil {
		return "", err
	}
	return c.o.Transport.Share(ctx, dir)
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

// byVersion groups the entries of every lock file by provider and version, in the order they first appear.
func byVersion(locks []lock) [][]lock {
	var groups [][]lock
	// Put each entry with those of the same provider and version
	for _, l := range locks {
		i := slices.IndexFunc(groups, func(g []lock) bool { return g[0].addr() == l.addr() && g[0].version == l.version })
		// Start a group for a provider version seen first
		if i < 0 {
			groups = append(groups, []lock{l})
			continue
		}
		groups[i] = append(groups[i], l)
	}
	return groups
}

// fileName is the name a package takes in the packed layout of a filesystem mirror.
func fileName(l lock, platform string) string {
	return "terraform-provider-" + l.kind + "_" + l.version + "_" + platform + ".zip"
}

// ready hands back the package of a provider version from the cache, downloading and verifying it where the cache
// lacks it, so it matches every entry of the group.
func (c *Cache) ready(ctx context.Context, reg *registries, group []lock) (held, error) {
	l := group[0]
	name := fileName(l, c.o.Platform)
	rel := path.Join(l.host, l.namespace, l.kind, name)
	// Take a package the cache holds by a zip checksum the lock files name
	for _, sum := range zipsOf(group) {
		p := filepath.Join(c.o.Dir, packagesDir, sum, name)
		// Try the next checksum where the cache lacks this one
		if _, err := os.Stat(p); err != nil {
			continue
		}
		// Hand back a cached package that matches every entry
		if err := matchesAll(group, p, sum); err == nil {
			return held{rel: rel, path: p, sum: sum}, nil
		}
	}
	d, err := reg.describe(ctx, l, c.o.Platform)
	// Hand back a package the registry fails to describe
	if err != nil {
		return held{}, err
	}
	// Turn away a package the lock files rule out before it downloads
	if err := mayMatchAll(group, d.Sum); err != nil {
		return held{}, fmt.Errorf("provider %s %s for %s: zh:%s %w", l.addr(), l.version, c.o.Platform, d.Sum, err)
	}
	cached := filepath.Join(c.o.Dir, packagesDir, d.Sum, name)
	// Take a package the cache holds by the registry's checksum, as a lock file with content hashes alone finds it
	if _, err := os.Stat(cached); err == nil && matchesAll(group, cached, d.Sum) == nil {
		return held{rel: rel, path: cached, sum: d.Sum}, nil
	}
	p, err := c.store(ctx, reg, group, d, name)
	// Hand back a package that fails to arrive or to verify
	if err != nil {
		return held{}, fmt.Errorf("provider %s %s for %s: %w", l.addr(), l.version, c.o.Platform, err)
	}
	return held{rel: rel, path: p, sum: d.Sum}, nil
}

// store downloads a package, checks it against the registry's checksum and every entry of the group, and keeps it in
// the cache under its checksum.
func (c *Cache) store(ctx context.Context, reg *registries, group []lock, d download, name string) (string, error) {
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
	// Turn away a download that matches no hash of an entry
	if err := matchesAll(group, tmp, sum); err != nil {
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

// zipsOf lists every zip checksum the entries of a group name, once each.
func zipsOf(group []lock) []string {
	var out []string
	// Gather each entry's checksums
	for _, l := range group {
		out = append(out, l.zips...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// mayMatchAll reports an entry the package's zip checksum fails and that names no content hash to try instead.
func mayMatchAll(group []lock, sum string) error {
	// Check each entry in turn
	for _, l := range group {
		// Report an entry with nothing left to match
		if !slices.Contains(l.zips, sum) && len(l.contents) == 0 {
			return errMismatch
		}
	}
	return nil
}

// matchesAll reports an entry the package at the path matches by neither its zip checksum nor its content hash.
func matchesAll(group []lock, p, sum string) error {
	var content string
	// Check each entry in turn
	for _, l := range group {
		// Take an entry that names the zip checksum
		if slices.Contains(l.zips, sum) {
			continue
		}
		// Hash the package's content once, where an entry needs it
		if content == "" && len(l.contents) > 0 {
			h, err := dirhash.HashZip(p, dirhash.Hash1)
			// Hand back a package that fails to read as a zip archive
			if err != nil {
				return err
			}
			content = h
		}
		// Report an entry the content hash fails too
		if !slices.Contains(l.contents, content) {
			return fmt.Errorf("zh:%s %w", sum, errMismatch)
		}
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

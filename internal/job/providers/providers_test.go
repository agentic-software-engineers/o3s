package providers_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	"golang.org/x/mod/sumdb/dirhash"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/job"
	"github.com/agentic-software-engineers/o3s/internal/job/providers"
	"github.com/agentic-software-engineers/o3s/internal/proxy"
)

// httpsPort is the port the registry and its downloads answer on.
const httpsPort = 443

// registry is a provider registry on the machine the test runs on, serving the packages it holds by file name.
type registry struct {
	srv      *httptest.Server
	packages map[string][]byte
	swapped  []byte
	answered atomic.Int32
	// elsewhere names each package's download on another host, apart from the registry's.
	elsewhere bool
	// redirect answers each download with a redirect to another host.
	redirect bool
	// moved counts the downloads the other host answers.
	moved atomic.Int32
	// arrived hears of each download, which then waits for proceed, where the test holds downloads back.
	arrived, proceed chan struct{}
}

// newRegistry raises a registry that serves the packages, each by the file name the registry protocol gives it.
func newRegistry(t *testing.T, packages map[string][]byte) *registry {
	t.Helper()
	r := &registry{packages: packages}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/terraform.json", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"providers.v1": "/v1/providers/"}`))
	})
	mux.HandleFunc("GET /v1/providers/{ns}/{type}/{version}/download/{os}/{arch}", r.describe)
	mux.HandleFunc("GET /files/{name}", r.serve)
	mux.HandleFunc("GET /moved/{name}", func(w http.ResponseWriter, req *http.Request) {
		r.moved.Add(1)
		_, _ = w.Write(r.packages[req.PathValue("name")])
	})
	r.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.answered.Add(1)
		mux.ServeHTTP(w, req)
	}))
	t.Cleanup(r.srv.Close)
	return r
}

// describe answers where a package lies and its checksum, as the registry protocol's download endpoint does.
func (r *registry) describe(w http.ResponseWriter, req *http.Request) {
	name := fmt.Sprintf("terraform-provider-%s_%s_%s_%s.zip", req.PathValue("type"), req.PathValue("version"), req.PathValue("os"), req.PathValue("arch"))
	data, ok := r.packages[name]
	// Answer a version or platform the registry lacks as missing
	if !ok {
		http.NotFound(w, req)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"protocols":    []string{"5.0"},
		"os":           req.PathValue("os"),
		"arch":         req.PathValue("arch"),
		"filename":     name,
		"download_url": r.downloadURL(name),
		"shasum":       sum(data),
	})
}

// downloadURL is where the registry says a package lies, below its own address or on the other host.
func (r *registry) downloadURL(name string) string {
	// Name the other host where the test moves the download there
	if r.elsewhere {
		return "https://" + fixture.OtherHost + "/moved/" + name
	}
	return "../../../../../../../files/" + name
}

// serve answers a package by its file name, or the swapped data in its place where the test swaps it.
func (r *registry) serve(w http.ResponseWriter, req *http.Request) {
	data, ok := r.packages[req.PathValue("name")]
	// Answer a package the registry lacks as missing
	if !ok {
		http.NotFound(w, req)
		return
	}
	// Hold the download back until the test lets it proceed
	if r.arrived != nil {
		r.arrived <- struct{}{}
		<-r.proceed
	}
	// Send the download on to the other host where the test redirects it
	if r.redirect {
		http.Redirect(w, req, "https://"+fixture.OtherHost+"/moved/"+fileName(fixture.ProviderVersion), http.StatusFound)
		return
	}
	// Serve the swapped data where the test swaps the package
	if r.swapped != nil {
		data = r.swapped
	}
	_, _ = w.Write(data)
}

// roots trusts the registry's certificate.
func (r *registry) roots() *x509.CertPool {
	pool := x509.NewCertPool()
	pool.AddCert(r.srv.Certificate())
	return pool
}

// internet resolves every name to the example address and reaches the registry there.
type internet struct {
	registry string
}

// LookupNetIP answers every name with the example address.
func (internet) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	return []netip.Addr{netip.MustParseAddr(fixture.Address)}, nil
}

// dial reaches the registry, wherever the proxy aims.
func (i internet) dial(ctx context.Context, network, _ string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, network, i.registry)
}

// docker is the Docker a job runs on, which offers a host folder at the same path.
type docker struct {
	job.Transport
	shared []string
}

// Share offers the folder where it lies.
func (d *docker) Share(_ context.Context, dir string) (string, error) {
	d.shared = append(d.shared, dir)
	return dir, nil
}

// commitFiles makes a repository in the project's folder of a folder of copies of its own, with one commit of the files
// beside a file of the stack, and hands back the source of that commit.
func commitFiles(t *testing.T, files map[string][]byte) job.Source {
	t.Helper()
	copies := t.TempDir()
	dir := filepath.Join(copies, filepath.FromSlash(fixture.Project))
	repo, err := git.PlainInit(dir, false)
	// Stop when the repository stays unmade
	if err != nil {
		t.Fatalf("Setup: PlainInit = %v", err)
	}
	wt, _ := repo.Worktree()
	all := map[string][]byte{fixture.EncryptedState: []byte(fixture.Message)}
	maps.Copy(all, files)
	// Write and stage every file
	for name, content := range all {
		p := filepath.Join(dir, filepath.FromSlash(name))
		_ = os.MkdirAll(filepath.Dir(p), 0o750)
		// Stop when a file stays unwritten
		if err := os.WriteFile(p, content, 0o600); err != nil {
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
	src, err := job.NewSource(t.Context(), pushed{refs: map[string]string{fixture.Branch: h.String()}}, config.Job{Project: fixture.Project, From: config.FromMain}, copies, nil, h.String())
	// Stop when the source stays unmade
	if err != nil {
		t.Fatalf("Setup: NewSource = %v", err)
	}
	return src
}

// pushed reads the copies on the host, its origin serving the refs given.
type pushed struct {
	job.Git
	refs map[string]string
}

// RemoteRefs hands back the refs the origin serves.
func (p pushed) RemoteRefs(context.Context, string, *job.Credential) (map[string]string, error) {
	return p.refs, nil
}

// fileName is the name the registry protocol gives a provider's package for a version on the platform.
func fileName(version string) string {
	return "terraform-provider-" + fixture.ProviderType + "_" + version + "_" + fixture.ProviderPlatform + ".zip"
}

// source is the provider's address as a lock file names it.
func source() string {
	return fixture.Host + "/" + fixture.ProviderNamespace + "/" + fixture.ProviderType
}

// pack makes a provider's package, a zip archive holding one executable with the content given.
func pack(t *testing.T, content string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	f, err := w.Create("terraform-provider-" + fixture.ProviderType)
	// Stop when the archive refuses its file
	if err != nil {
		t.Fatalf("Setup: Create = %v", err)
	}
	_, _ = f.Write([]byte(content))
	// Stop when the archive fails to close
	if err := w.Close(); err != nil {
		t.Fatalf("Setup: Close = %v", err)
	}
	return buf.Bytes()
}

// sum is the SHA-256 checksum of the data in hex.
func sum(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// h1 is the hash of a package's content, as a lock file's h1: entry holds it.
func h1(t *testing.T, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "package.zip")
	// Stop when the package stays unwritten
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatalf("Setup: WriteFile = %v", err)
	}
	h, err := dirhash.HashZip(p, dirhash.Hash1)
	// Stop when the package fails to hash
	if err != nil {
		t.Fatalf("Setup: HashZip = %v", err)
	}
	return h
}

// lockFile writes a lock file that pins the provider at the version with the hashes.
func lockFile(version string, hashes ...string) []byte {
	var b strings.Builder
	b.WriteString("provider \"" + source() + "\" {\n  version     = \"" + version + "\"\n  constraints = \"~> 1.0\"\n")
	// Write the hashes where the lock file names any
	if len(hashes) > 0 {
		b.WriteString("  hashes = [\n")
		// Write each hash on its own line
		for _, h := range hashes {
			b.WriteString("    \"" + h + "\",\n")
		}
		b.WriteString("  ]\n")
	}
	b.WriteString("}\n")
	return []byte(b.String())
}

// setup readies a cache that reaches the registry through a proxy allowing the hosts, and a commit of the files.
func setup(t *testing.T, r *registry, files map[string][]byte, hosts ...config.Host) (*providers.Cache, *docker, job.Source) {
	t.Helper()
	inet := internet{registry: r.srv.Listener.Addr().String()}
	p := proxy.New(proxy.Options{
		Policy:   (&config.Config{Hosts: hosts}).In(config.Run),
		Dial:     inet.dial,
		Resolver: inet,
	})
	t.Cleanup(func() { _ = p.Close() })
	d := &docker{}
	c := providers.New(providers.Options{
		Dir:       t.TempDir(),
		Transport: d,
		Repos:     job.Git{},
		Proxy:     p.Handle,
		Roots:     r.roots(),
		Platform:  fixture.ProviderPlatform,
	})
	return c, d, commitFiles(t, files)
}

// aJob is a job whose steps run in the folder of the provider lock file, fetching its providers from the registry's
// host, its containers reaching another host.
func aJob() config.Job {
	return config.Job{
		Name: fixture.Job, Dir: fixture.JobDir,
		Hosts:     []config.JobHost{{Name: fixture.Subdomain, Ports: []int{httpsPort}}},
		Providers: []string{fixture.Host},
	}
}

// otherHost lets the other host through on the HTTPS port.
func otherHost() config.Host {
	return config.Host{Name: fixture.OtherHost, Ports: []int{httpsPort}, NeededBy: config.NeededBy{Run: []string{fixture.Job}}}
}

// registryHost lets the registry's host through on the HTTPS port.
func registryHost() config.Host {
	return config.Host{Name: fixture.Host, Ports: []int{httpsPort}, NeededBy: config.NeededBy{Run: []string{fixture.Job}}}
}

// mirrored reads the package of a version in the mirror's folder.
func mirrored(dir, version string) ([]byte, error) {
	return os.ReadFile(filepath.Join(dir, "mirror", fixture.Host, fixture.ProviderNamespace, fixture.ProviderType, fileName(version)))
}

// A provider the lock file pins lands in the mirror in the packed layout, once its zip hash matches.
func TestMirrorHoldsTheProviderALockFilePins(t *testing.T) {
	pkg := pack(t, fixture.Message)
	r := newRegistry(t, map[string][]byte{fileName(fixture.ProviderVersion): pkg})
	c, _, src := setup(t, r, map[string][]byte{fixture.ProviderLockFile: lockFile(fixture.ProviderVersion, "zh:"+sum(pkg))}, registryHost())

	dir, _, err := c.Mirror(t.Context(), src, aJob())

	got, readErr := mirrored(dir, fixture.ProviderVersion)
	// Require the package in its place in the mirror
	if err != nil || readErr != nil || !bytes.Equal(got, pkg) {
		t.Errorf("Mirror = %v, package %v, want nil and the registry's package", err, readErr)
	}
}

// A job that names no folder has its lock file read at the checkout's root.
func TestMirrorReadsTheLockFileAtTheRootOfAJobWithoutAFolder(t *testing.T) {
	pkg := pack(t, fixture.Message)
	r := newRegistry(t, map[string][]byte{fileName(fixture.ProviderVersion): pkg})
	c, _, src := setup(t, r, map[string][]byte{filepath.Base(fixture.ProviderLockFile): lockFile(fixture.ProviderVersion, "zh:"+sum(pkg))}, registryHost())
	j := aJob()
	j.Dir = ""

	dir, _, err := c.Mirror(t.Context(), src, j)

	got, readErr := mirrored(dir, fixture.ProviderVersion)
	// Require the package in its place in the mirror
	if err != nil || readErr != nil || !bytes.Equal(got, pkg) {
		t.Errorf("Mirror = %v, package %v, want nil and the registry's package", err, readErr)
	}
}

// The mirror's folder is the one the transport offers to the job's Docker.
func TestMirrorOffersItsFolderThroughTheTransport(t *testing.T) {
	r := newRegistry(t, nil)
	c, d, src := setup(t, r, nil, registryHost())

	dir, _, err := c.Mirror(t.Context(), src, aJob())

	// Require the folder the transport shared
	if err != nil || len(d.shared) != 1 || d.shared[0] != dir {
		t.Errorf("Mirror = %q, %v, shared %v, want the one shared folder", dir, err, d.shared)
	}
}

// The mirror's CLI config points OpenTofu at the mirror alone, so init reaches no registry.
func TestMirrorPointsOpenTofuAtTheMirrorAlone(t *testing.T) {
	r := newRegistry(t, nil)
	c, _, src := setup(t, r, nil, registryHost())

	dir, _, err := c.Mirror(t.Context(), src, aJob())

	got, readErr := os.ReadFile(filepath.Join(dir, job.ProvidersConfig))
	want := "provider_installation {\n  filesystem_mirror {\n    path = \"" + job.ProvidersDir + "/mirror\"\n  }\n}\n"
	// Require a config that names the mirror as the one way to install
	if err != nil || readErr != nil || string(got) != want {
		t.Errorf("Mirror = %v, config %q (%v), want %q", err, got, readErr, want)
	}
}

// A source without a lock file gets a mirror that holds no provider, and reaches no registry.
func TestMirrorHoldsNothingWhereTheSourceNamesNoProvider(t *testing.T) {
	r := newRegistry(t, nil)
	c, _, src := setup(t, r, nil, registryHost())

	dir, _, err := c.Mirror(t.Context(), src, aJob())

	entries, readErr := os.ReadDir(filepath.Join(dir, "mirror"))
	// Require an empty mirror and a registry left alone
	if err != nil || readErr != nil || len(entries) != 0 || r.answered.Load() != 0 {
		t.Errorf("Mirror = %v, entries %d (%v), registry answered %d, want none", err, len(entries), readErr, r.answered.Load())
	}
}

// A package whose zip hash the lock file lacks is turned away, and nothing is shared.
func TestMirrorRefusesAPackageTheLockFileLacks(t *testing.T) {
	pkg := pack(t, fixture.Message)
	r := newRegistry(t, map[string][]byte{fileName(fixture.ProviderVersion): pkg})
	c, d, src := setup(t, r, map[string][]byte{fixture.ProviderLockFile: lockFile(fixture.ProviderVersion, "zh:"+sum(pack(t, fixture.Reply)))}, registryHost())

	_, _, err := c.Mirror(t.Context(), src, aJob())

	// Require a refusal before anything is shared
	if err == nil || len(d.shared) != 0 {
		t.Errorf("Mirror = %v, shared %v, want a refusal and nothing shared", err, d.shared)
	}
}

// A download that differs from the checksum the lock file and the registry name is turned away.
func TestMirrorRefusesADownloadThatDiffersFromItsChecksum(t *testing.T) {
	pkg := pack(t, fixture.Message)
	r := newRegistry(t, map[string][]byte{fileName(fixture.ProviderVersion): pkg})
	r.swapped = pack(t, fixture.Reply)
	c, d, src := setup(t, r, map[string][]byte{fixture.ProviderLockFile: lockFile(fixture.ProviderVersion, "zh:"+sum(pkg))}, registryHost())

	_, _, err := c.Mirror(t.Context(), src, aJob())

	// Require a refusal before anything is shared
	if err == nil || len(d.shared) != 0 {
		t.Errorf("Mirror = %v, shared %v, want a refusal and nothing shared", err, d.shared)
	}
}

// A lock file that names only the h1: hash of the package's content verifies the package by that hash.
func TestMirrorVerifiesAPackageByItsH1Hash(t *testing.T) {
	pkg := pack(t, fixture.Message)
	r := newRegistry(t, map[string][]byte{fileName(fixture.ProviderVersion): pkg})
	c, _, src := setup(t, r, map[string][]byte{fixture.ProviderLockFile: lockFile(fixture.ProviderVersion, h1(t, pkg))}, registryHost())

	dir, _, err := c.Mirror(t.Context(), src, aJob())

	got, readErr := mirrored(dir, fixture.ProviderVersion)
	// Require the package in the mirror
	if err != nil || readErr != nil || !bytes.Equal(got, pkg) {
		t.Errorf("Mirror = %v, package %v, want nil and the registry's package", err, readErr)
	}
}

// A package whose content differs from the lock file's h1: hash is turned away.
func TestMirrorRefusesAPackageThatDiffersFromItsH1Hash(t *testing.T) {
	pkg := pack(t, fixture.Message)
	r := newRegistry(t, map[string][]byte{fileName(fixture.ProviderVersion): pkg})
	c, _, src := setup(t, r, map[string][]byte{fixture.ProviderLockFile: lockFile(fixture.ProviderVersion, h1(t, pack(t, fixture.Reply)))}, registryHost())

	_, _, err := c.Mirror(t.Context(), src, aJob())

	// Require a refusal
	if err == nil {
		t.Error("Mirror = nil, want a refusal of a package that differs from its h1: hash")
	}
}

// A lock file entry without hashes is turned away, since nothing verifies its package.
func TestMirrorRefusesALockFileEntryWithoutHashes(t *testing.T) {
	pkg := pack(t, fixture.Message)
	r := newRegistry(t, map[string][]byte{fileName(fixture.ProviderVersion): pkg})
	c, _, src := setup(t, r, map[string][]byte{fixture.ProviderLockFile: lockFile(fixture.ProviderVersion)}, registryHost())

	_, _, err := c.Mirror(t.Context(), src, aJob())

	// Require a refusal before the registry is asked
	if err == nil || r.answered.Load() != 0 {
		t.Errorf("Mirror = %v, registry answered %d, want a refusal and none", err, r.answered.Load())
	}
}

// A lock file that names a provider by an address that climbs out of the mirror is turned away.
func TestMirrorRefusesAnAddressThatClimbsOut(t *testing.T) {
	r := newRegistry(t, nil)
	lock := []byte("provider \"" + fixture.Host + "/../" + fixture.ProviderType + "\" {\n  version = \"" + fixture.ProviderVersion + "\"\n  hashes = [\"zh:" + sum(nil) + "\"]\n}\n")
	c, _, src := setup(t, r, map[string][]byte{fixture.ProviderLockFile: lock}, registryHost())

	_, _, err := c.Mirror(t.Context(), src, aJob())

	// Require a refusal before the registry is asked
	if err == nil || r.answered.Load() != 0 {
		t.Errorf("Mirror = %v, registry answered %d, want a refusal and none", err, r.answered.Load())
	}
}

// A lock file that pins one provider twice is turned away, as OpenTofu turns it away.
func TestMirrorRefusesALockFileThatPinsAProviderTwice(t *testing.T) {
	pkg, other := pack(t, fixture.Message), pack(t, fixture.Reply)
	r := newRegistry(t, map[string][]byte{fileName(fixture.ProviderVersion): pkg, fileName(fixture.OtherProviderVersion): other})
	lock := append(lockFile(fixture.ProviderVersion, "zh:"+sum(pkg)), lockFile(fixture.OtherProviderVersion, "zh:"+sum(other))...)
	c, _, src := setup(t, r, map[string][]byte{fixture.ProviderLockFile: lock}, registryHost())

	_, _, err := c.Mirror(t.Context(), src, aJob())

	// Require a refusal before the registry is asked
	if err == nil || r.answered.Load() != 0 {
		t.Errorf("Mirror = %v, registry answered %d, want a refusal and none", err, r.answered.Load())
	}
}

// A lock file that fails to parse is turned away.
func TestMirrorRefusesALockFileThatFailsToParse(t *testing.T) {
	r := newRegistry(t, nil)
	c, _, src := setup(t, r, map[string][]byte{fixture.ProviderLockFile: []byte("provider {")}, registryHost())

	_, _, err := c.Mirror(t.Context(), src, aJob())

	// Require a refusal
	if err == nil {
		t.Error("Mirror = nil, want a refusal of a lock file that fails to parse")
	}
}

// A provider already in the cache fills the next mirror without the registry.
func TestMirrorTakesACachedProviderWithoutTheRegistry(t *testing.T) {
	pkg := pack(t, fixture.Message)
	r := newRegistry(t, map[string][]byte{fileName(fixture.ProviderVersion): pkg})
	c, _, src := setup(t, r, map[string][]byte{fixture.ProviderLockFile: lockFile(fixture.ProviderVersion, "zh:"+sum(pkg))}, registryHost())
	// Stop when the first mirror fails
	if _, _, err := c.Mirror(t.Context(), src, aJob()); err != nil {
		t.Fatalf("Setup: Mirror = %v", err)
	}
	r.srv.Close()

	dir, _, err := c.Mirror(t.Context(), src, aJob())

	got, readErr := mirrored(dir, fixture.ProviderVersion)
	// Require the package from the cache
	if err != nil || readErr != nil || !bytes.Equal(got, pkg) {
		t.Errorf("Mirror = %v, package %v, want nil and the cached package", err, readErr)
	}
}

// The lock file of the job's folder alone fills the mirror, every other lock file of the checkout left aside.
func TestMirrorReadsTheLockFileOfTheJobsFolderAlone(t *testing.T) {
	pkg, other := pack(t, fixture.Message), pack(t, fixture.Reply)
	r := newRegistry(t, map[string][]byte{fileName(fixture.ProviderVersion): pkg, fileName(fixture.OtherProviderVersion): other})
	c, _, src := setup(t, r, map[string][]byte{
		fixture.ProviderLockFile:      lockFile(fixture.ProviderVersion, "zh:"+sum(pkg)),
		fixture.OtherProviderLockFile: lockFile(fixture.OtherProviderVersion, "zh:"+sum(other)),
	}, registryHost())

	dir, _, err := c.Mirror(t.Context(), src, aJob())

	first, firstErr := mirrored(dir, fixture.ProviderVersion)
	_, secondErr := mirrored(dir, fixture.OtherProviderVersion)
	// Require the version of the job's folder alone in the mirror
	if err != nil || firstErr != nil || !bytes.Equal(first, pkg) || !errors.Is(secondErr, fs.ErrNotExist) {
		t.Errorf("Mirror = %v, packages %v and %v, want nil and the job's package alone", err, firstErr, secondErr)
	}
}

// The registry stays out of reach where the proxy's allowlist lacks its host.
func TestMirrorReachesTheRegistryThroughTheProxyAlone(t *testing.T) {
	pkg := pack(t, fixture.Message)
	r := newRegistry(t, map[string][]byte{fileName(fixture.ProviderVersion): pkg})
	c, _, src := setup(t, r, map[string][]byte{fixture.ProviderLockFile: lockFile(fixture.ProviderVersion, "zh:"+sum(pkg))})

	_, _, err := c.Mirror(t.Context(), src, aJob())

	// Require a refusal with the registry left alone
	if err == nil || r.answered.Load() != 0 {
		t.Errorf("Mirror = %v, registry answered %d, want a refusal and none", err, r.answered.Load())
	}
}

// The registry stays out of reach where the job's provider hosts lack it, though its containers' hosts and the proxy
// hold it, and the refusal names the list to extend apart from the containers' list.
func TestMirrorFetchesFromTheJobsProviderHostsAlone(t *testing.T) {
	pkg := pack(t, fixture.Message)
	r := newRegistry(t, map[string][]byte{fileName(fixture.ProviderVersion): pkg})
	c, _, src := setup(t, r, map[string][]byte{fixture.ProviderLockFile: lockFile(fixture.ProviderVersion, "zh:"+sum(pkg))}, registryHost())
	j := aJob()
	j.Providers = nil
	j.Hosts = []config.JobHost{{Name: fixture.Host, Ports: []int{httpsPort}}}

	_, _, err := c.Mirror(t.Context(), src, j)

	// Require a refusal that names both lists, with the registry left alone
	if !errors.Is(err, providers.ErrOutsideTheJob) || !strings.Contains(fmt.Sprint(err), `"providers"`) || !strings.Contains(fmt.Sprint(err), `"hosts"`) || r.answered.Load() != 0 {
		t.Errorf("Mirror = %v, registry answered %d, want %v naming both lists and none", err, r.answered.Load(), providers.ErrOutsideTheJob)
	}
}

// A download the registry names on a host outside the job's provider hosts is turned away before it is fetched.
func TestMirrorRefusesADownloadOnAHostOutsideTheJob(t *testing.T) {
	pkg := pack(t, fixture.Message)
	r := newRegistry(t, map[string][]byte{fileName(fixture.ProviderVersion): pkg})
	r.elsewhere = true
	c, _, src := setup(t, r, map[string][]byte{fixture.ProviderLockFile: lockFile(fixture.ProviderVersion, "zh:"+sum(pkg))}, registryHost(), otherHost())

	_, _, err := c.Mirror(t.Context(), src, aJob())

	// Require a refusal with the other host left alone
	if !errors.Is(err, providers.ErrOutsideTheJob) || r.moved.Load() != 0 {
		t.Errorf("Mirror = %v, other host answered %d, want %v and none", err, r.moved.Load(), providers.ErrOutsideTheJob)
	}
}

// A redirect to a host outside the job's provider hosts is turned away before it is followed.
func TestMirrorRefusesARedirectToAHostOutsideTheJob(t *testing.T) {
	pkg := pack(t, fixture.Message)
	r := newRegistry(t, map[string][]byte{fileName(fixture.ProviderVersion): pkg})
	r.redirect = true
	c, _, src := setup(t, r, map[string][]byte{fixture.ProviderLockFile: lockFile(fixture.ProviderVersion, "zh:"+sum(pkg))}, registryHost(), otherHost())

	_, _, err := c.Mirror(t.Context(), src, aJob())

	// Require a refusal with the other host left alone
	if !errors.Is(err, providers.ErrOutsideTheJob) || r.moved.Load() != 0 {
		t.Errorf("Mirror = %v, other host answered %d, want %v and none", err, r.moved.Load(), providers.ErrOutsideTheJob)
	}
}

// A download and a registry's document each stay within their bounds, a package within 1 GiB and a document within
// 64 KiB.
func TestMirrorBoundsADownloadAndADocument(t *testing.T) {
	// Require the bounds a pull request's registry meets
	if *providers.MaxPackage != 1<<30 || *providers.MaxDocument != 64<<10 {
		t.Errorf("bounds %d and %d, want 1 GiB and 64 KiB", *providers.MaxPackage, *providers.MaxDocument)
	}
}

// A package larger than its bound is turned away, and nothing is shared.
func TestMirrorRefusesAPackageLargerThanItsBound(t *testing.T) {
	pkg := pack(t, fixture.Message)
	bound(t, providers.MaxPackage, int64(len(pkg)-1))
	r := newRegistry(t, map[string][]byte{fileName(fixture.ProviderVersion): pkg})
	c, d, src := setup(t, r, map[string][]byte{fixture.ProviderLockFile: lockFile(fixture.ProviderVersion, "zh:"+sum(pkg))}, registryHost())

	_, _, err := c.Mirror(t.Context(), src, aJob())

	// Require a refusal that names the bound, before anything is shared
	if !errors.Is(err, job.ErrTooLarge) || len(d.shared) != 0 {
		t.Errorf("Mirror = %v, shared %v, want %v and nothing shared", err, d.shared, job.ErrTooLarge)
	}
}

// A registry's document larger than its bound is turned away.
func TestMirrorRefusesADocumentLargerThanItsBound(t *testing.T) {
	pkg := pack(t, fixture.Message)
	bound(t, providers.MaxDocument, 8)
	r := newRegistry(t, map[string][]byte{fileName(fixture.ProviderVersion): pkg})
	c, _, src := setup(t, r, map[string][]byte{fixture.ProviderLockFile: lockFile(fixture.ProviderVersion, "zh:"+sum(pkg))}, registryHost())

	_, _, err := c.Mirror(t.Context(), src, aJob())

	// Require a refusal that names the bound
	if !errors.Is(err, job.ErrTooLarge) {
		t.Errorf("Mirror = %v, want %v", err, job.ErrTooLarge)
	}
}

// bound sets a bound for the test, and puts it back once the test ends.
func bound(t *testing.T, at *int64, n int64) {
	t.Helper()
	was := *at
	*at = n
	t.Cleanup(func() { *at = was })
}

// A provider address in any case lands in the mirror in lower case, the way OpenTofu reads it.
func TestMirrorLowersTheProvidersAddress(t *testing.T) {
	pkg := pack(t, fixture.Message)
	r := newRegistry(t, map[string][]byte{fileName(fixture.ProviderVersion): pkg})
	lock := bytes.Replace(lockFile(fixture.ProviderVersion, "zh:"+sum(pkg)), []byte(source()), []byte(strings.ToUpper(source())), 1)
	c, _, src := setup(t, r, map[string][]byte{fixture.ProviderLockFile: lock}, registryHost())

	dir, _, err := c.Mirror(t.Context(), src, aJob())

	got, readErr := mirrored(dir, fixture.ProviderVersion)
	// Require the package at the lower-case path
	if err != nil || readErr != nil || !bytes.Equal(got, pkg) {
		t.Errorf("Mirror = %v, package %v, want nil and the registry's package", err, readErr)
	}
}

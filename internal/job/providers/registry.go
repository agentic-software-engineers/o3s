package providers

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// sha256Size is the length of a SHA-256 checksum, in bytes.
const sha256Size = sha256.Size

// The registry protocol's fixed parts, as OpenTofu's remote service discovery and provider registry protocol name them.
const (
	// discoveryPath is where a host lists the services it offers.
	discoveryPath = "/.well-known/terraform.json"
	// providersService names the provider registry protocol in the discovery document.
	providersService = "providers.v1"
)

// The bounds of what the client reads from a registry, which a pull request's lock file may name.
var (
	// maxPackage is the largest package the client downloads.
	maxPackage int64 = 1 << 30
	// maxDocument is the largest JSON document of a registry the client reads.
	maxDocument int64 = 64 << 10
)

// ErrTooLarge marks a package or a registry's document larger than its bound.
var ErrTooLarge = errors.New("larger than its bound")

// The ports a request reaches where its address names none.
const (
	httpsPort = 443
	httpPort  = 80
)

// proxyAddress names the proxy in each request, whose connections the dial hands to the proxy's handler.
var proxyAddress = &url.URL{Scheme: "http", Host: "o3s-proxy"}

// registries reaches provider registries and their downloads through the proxy, one discovery per host.
type registries struct {
	client *http.Client
	bases  map[string]*url.URL
}

// newRegistries makes a client whose every connection goes to the proxy's handler for as long as the context lasts,
// trusting the roots given or the system's. Each request, a redirect's among them, reaches the proxy only where the
// allowlist lets its host through.
func newRegistries(ctx context.Context, proxy relay.Handler, roots *x509.CertPool, allow *config.Config) *registries {
	t := &http.Transport{
		Proxy: func(req *http.Request) (*url.URL, error) {
			// Keep a request to a host outside the allowlist on the host
			if _, ok := allow.Rule(config.Run, "tcp", req.URL.Hostname(), portOf(req.URL)); !ok {
				return nil, fmt.Errorf(`%s is %w: add it to the job's "providers", as its "hosts" serve its containers alone`, req.URL.Hostname(), ErrOutsideTheJob)
			}
			return proxyAddress, nil
		},
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			here, there := net.Pipe()
			go proxy(ctx, there)
			return here, nil
		},
		TLSClientConfig:   &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
		ForceAttemptHTTP2: true,
	}
	return &registries{client: &http.Client{Transport: t}, bases: map[string]*url.URL{}}
}

// portOf is the port an address reaches, the scheme's own where it names none.
func portOf(u *url.URL) int {
	// Take the port the address names
	if p, err := strconv.Atoi(u.Port()); err == nil {
		return p
	}
	// Take the scheme's own port
	if u.Scheme == "http" {
		return httpPort
	}
	return httpsPort
}

// close lets go of the connections the client keeps.
func (r *registries) close() {
	r.client.CloseIdleConnections()
}

// download is what the registry says of a provider's package for one platform.
type download struct {
	// URL is where the package lies, resolved against the answer's own address.
	URL *url.URL
	// Sum is the SHA-256 checksum of the package's zip archive, in lower-case hex.
	Sum string
}

// describe asks the provider's registry where its package for the version and platform lies, and its checksum.
func (r *registries) describe(ctx context.Context, l lock, platform string) (download, error) {
	base, err := r.base(ctx, l.host)
	// Hand back a registry that offers no provider service
	if err != nil {
		return download{}, err
	}
	osName, arch, _ := strings.Cut(platform, "_")
	ref := &url.URL{Path: strings.Join([]string{url.PathEscape(l.namespace), url.PathEscape(l.kind), url.PathEscape(l.version), "download", osName, arch}, "/")}
	at := base.ResolveReference(ref)
	var body struct {
		DownloadURL string `json:"download_url"`
		Shasum      string `json:"shasum"`
	}
	// Hand back a description that fails to arrive or read
	if err := r.getJSON(ctx, at, &body); err != nil {
		return download{}, fmt.Errorf("provider %s %s for %s: %w", l.addr(), l.version, platform, err)
	}
	loc, err := url.Parse(body.DownloadURL)
	// Hand back a download address that fails to read
	if err != nil || body.DownloadURL == "" {
		return download{}, fmt.Errorf("provider %s %s names no download address: %q", l.addr(), l.version, body.DownloadURL)
	}
	sum := strings.ToLower(body.Shasum)
	// Turn away a checksum other than a SHA-256 checksum in hex
	if b, err := hex.DecodeString(sum); err != nil || len(b) != sha256Size {
		return download{}, fmt.Errorf("provider %s %s names no SHA-256 checksum: %q", l.addr(), l.version, body.Shasum)
	}
	return download{URL: at.ResolveReference(loc), Sum: sum}, nil
}

// base finds the address of a host's provider registry through its discovery document, once per host.
func (r *registries) base(ctx context.Context, host string) (*url.URL, error) {
	// Take the address found before
	if b, ok := r.bases[host]; ok {
		return b, nil
	}
	at := &url.URL{Scheme: "https", Host: host, Path: discoveryPath}
	var services map[string]any
	// Hand back a discovery document that fails to arrive or read
	if err := r.getJSON(ctx, at, &services); err != nil {
		return nil, fmt.Errorf("discover %s: %w", host, err)
	}
	raw, _ := services[providersService].(string)
	ref, err := url.Parse(raw)
	// Turn away a host that offers no provider registry
	if err != nil || raw == "" {
		return nil, fmt.Errorf("%s offers no %s service", host, providersService)
	}
	b := at.ResolveReference(ref)
	// Read every address below the registry's as a path under it
	if !strings.HasSuffix(b.Path, "/") {
		b.Path += "/"
	}
	r.bases[host] = b
	return b, nil
}

// getJSON reads the JSON document at an address into the value.
func (r *registries) getJSON(ctx context.Context, at *url.URL, v any) error {
	body, err := r.open(ctx, at)
	// Hand back a document that fails to arrive
	if err != nil {
		return err
	}
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, maxDocument+1))
	// Hand back a document that breaks off part way
	if err != nil {
		return err
	}
	// Turn away a document larger than its bound
	if int64(len(data)) > maxDocument {
		return fmt.Errorf("%s is %w of %d bytes", at.Redacted(), ErrTooLarge, maxDocument)
	}
	return json.Unmarshal(data, v)
}

// fetch downloads the package into a new file of the folder, and hands back its path with its SHA-256 checksum.
func (r *registries) fetch(ctx context.Context, at *url.URL, dir string) (string, string, error) {
	body, err := r.open(ctx, at)
	// Hand back a package that fails to arrive
	if err != nil {
		return "", "", err
	}
	defer body.Close()
	f, err := os.CreateTemp(dir, ".download-*")
	// Hand back a folder that refuses a new file
	if err != nil {
		return "", "", err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(body, maxPackage+1))
	// Turn away a package larger than its bound
	if err == nil && n > maxPackage {
		err = fmt.Errorf("the package is %w of %d bytes", ErrTooLarge, maxPackage)
	}
	// Hand back a download that breaks off part way or runs past its bound, or a file that fails to close
	if err := errors.Join(err, f.Close()); err != nil {
		_ = os.Remove(f.Name())
		return "", "", fmt.Errorf("download %s: %w", at.Redacted(), err)
	}
	return f.Name(), hex.EncodeToString(h.Sum(nil)), nil
}

// open sends a GET to the address and hands back the body of a successful answer.
func (r *registries) open(ctx context.Context, at *url.URL) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, at.String(), nil)
	// Hand back a request that fails to build
	if err != nil {
		return nil, err
	}
	resp, err := r.client.Do(req)
	// Hand back an address out of reach
	if err != nil {
		return nil, err
	}
	// Turn away an answer other than the document itself
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("GET %s: %s", at.Redacted(), resp.Status)
	}
	return resp.Body, nil
}

package job

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
	"github.com/agentic-software-engineers/o3s/internal/audit"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/devcontainer"
	"github.com/agentic-software-engineers/o3s/internal/dns"
	"github.com/agentic-software-engineers/o3s/internal/proxy"
	"github.com/agentic-software-engineers/o3s/internal/size"
	"github.com/agentic-software-engineers/o3s/internal/standin"
)

// providersConfigVar is the variable that names the tools' CLI config file, which points them at the providers' mirror.
const providersConfigVar = "TF_CLI_CONFIG_FILE"

var (
	// ErrNoPlan marks plan steps that left no plan file.
	ErrNoPlan = errors.New("the plan steps wrote no plan file")
	// ErrPlanChanged marks a plan file whose hash differs from the one the user approved.
	ErrPlanChanged = errors.New("the plan file differs from the approved plan")
	// ErrPolicyChanged marks a job's policy that differs from the one its plan ran under.
	ErrPolicyChanged = errors.New("the job's policy differs from the one its plan ran under")
	// ErrPlanOnly marks a job that plans alone, which no apply follows.
	ErrPlanOnly = errors.New("the job plans alone")
	// ErrMissingValue marks a value the job's policy names that the decrypted files lack.
	ErrMissingValue = errors.New("value the decrypted files lack")
)

// Options are what a runner works with.
type Options struct {
	// Home is the home's folder on the host, whose dev container config holds the features a job may install.
	Home string
	// State is the folder on the host the plan files stay in between a job's two containers.
	State string
	// Transport is the Docker the job's containers run on.
	Transport Transport
	// Repos reads the checkout of the approved commit and the files the job's keys decrypt.
	Repos Repos
	// Providers readies the providers of a job's checkout, and the job fetches none of its own where it is empty.
	Providers Providers
	// Decrypter decrypts the job's files with keys that stay on the host.
	Decrypter Decrypter
	// CageImage is the cage image a job's image builds on, which names its digest.
	CageImage string
	// BridgeImage is the image the bridge to the host's sockets comes from, which names its digest.
	BridgeImage string
	// CA signs the certificates the job's proxy shows for a host whose secret it swaps in.
	CA *tls.Certificate
	// Roots are the CAs the job's proxy trusts a host's certificate by, and the system's where it is empty.
	Roots *x509.CertPool
	// MarkerKey is the key from which the marker a job sends in place of each secret derives.
	MarkerKey string
	// Env are the variables every job's container gets as NAME=value, the ones that point its tools at the proxy.
	Env []string
	// Trust names the variables that point a container's tools at the bundle of trusted CAs.
	Trust []string
	// Resolver finds the addresses of a job's host for its proxy, and the system's does where it is empty.
	Resolver proxy.Resolver
	// Upstream lists the nameservers of a job's DNS, and the host's own do where it is empty.
	Upstream dns.Upstream
	// Dial reaches an address the job's proxy checked, and a plain dialer does where it is empty.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
	// Log takes the diagnostics of a job's proxy and DNS.
	Log *slog.Logger
	// Audit records every decision of a job's proxy and DNS.
	Audit audit.Trail
}

// Runner runs a home's jobs, each phase in a fresh container of its own.
type Runner struct {
	o Options
}

// New makes a runner with the options.
func New(o Options) *Runner {
	// Ask the host's own nameservers while the options leave the upstream empty
	if o.Upstream == nil {
		o.Upstream = dns.System()
	}
	return &Runner{o: o}
}

// prepared is what both phases of a job share: the image they run, and the values the host decrypted.
type prepared struct {
	image  string
	values map[string]string
}

// prepare finds the job's features in the home, decrypts the values the job names, and builds the job's image where
// the Docker lacks it, all before any container runs.
func (r *Runner) prepare(ctx context.Context, j config.Job, src Source, log io.Writer) (prepared, error) {
	dc, err := devcontainer.Load(r.o.Home)
	// Hand back a home whose dev container config fails to read
	if err != nil {
		return prepared{}, err
	}
	features, err := Features(dc, j.Features)
	// Hand back a feature the home lacks
	if err != nil {
		return prepared{}, err
	}
	// Hand back a Docker that leaves a limit of the job unenforced
	if err := bounded(ctx, r.o.Transport); err != nil {
		return prepared{}, err
	}
	values, err := r.values(ctx, j, src)
	// Hand back values that fail to decrypt
	if err != nil {
		return prepared{}, err
	}
	img, err := ImageOf(r.o.CageImage, r.o.BridgeImage, r.caPEM(), features)
	// Hand back an image reference without its digest, or an image without the proxy's CA
	if err != nil {
		return prepared{}, err
	}
	id, err := ensure(ctx, r.o.Transport, img, log)
	// Hand back an image that fails to build
	if err != nil {
		return prepared{}, err
	}
	return prepared{image: id, values: values}, nil
}

// values decrypts the files the job's keys decrypt on the host, and hands back the value of each secret and plain
// value the job names.
func (r *Runner) values(ctx context.Context, j config.Job, src Source) (map[string]string, error) {
	all := map[string]string{}
	// Decrypt every file of every key
	for _, k := range j.Keys {
		// Decrypt each file the key decrypts
		for _, path := range k.Decrypts {
			files, err := r.o.Repos.Files(ctx, src, path)
			// Hand back a file the commit lacks
			if err != nil || files[path] == nil {
				return nil, fmt.Errorf("read %s at %s: %w", path, src.commit, errors.Join(err, errNoFile))
			}
			// Hand back a decrypter the host lacks
			if r.o.Decrypter == nil {
				return nil, fmt.Errorf("decrypt %s with %s: no decrypter on the host", path, k.Name)
			}
			opened, err := r.o.Decrypter.Decrypt(ctx, k.Name, path, files[path])
			// Hand back a file that fails to decrypt
			if err != nil {
				return nil, fmt.Errorf("decrypt %s with %s: %w", path, k.Name, err)
			}
			maps.Copy(all, opened)
		}
	}
	out := map[string]string{}
	// Take the value of every secret and plain value the job names
	for _, name := range named(j) {
		v, ok := all[name]
		// Name a value the files lack
		if !ok {
			return nil, fmt.Errorf("%w: %s", ErrMissingValue, name)
		}
		out[name] = v
	}
	return out, nil
}

// errNoFile notes a file the commit lacks.
var errNoFile = errors.New("the commit lacks the file")

// named lists the names of the job's secrets and plain values, each once.
func named(j config.Job) []string {
	names := slices.Clone(j.Plain)
	// Add every secret's name
	for _, s := range j.Secrets {
		names = append(names, s.Name)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// Plan runs the job's plan steps in a fresh container, and keeps the plan file they write on the host under its hash.
func (r *Runner) Plan(ctx context.Context, j config.Job, src Source, log io.Writer) (Plan, error) {
	p, err := r.prepare(ctx, j, src, log)
	// Hand back a job that fails to prepare
	if err != nil {
		return Plan{}, err
	}
	files, err := r.phase(ctx, j, src, p, config.PlanPhase, nil, []string{j.PlanFile}, log)
	// Hand back plan steps that fail
	if err != nil {
		return Plan{}, err
	}
	data, ok := files[j.PlanFile]
	// Name plan steps that wrote no plan file
	if !ok {
		return Plan{}, fmt.Errorf("%w at %s", ErrNoPlan, j.PlanFile)
	}
	hash := hashData(data)
	dir := filepath.Join(r.o.State, j.Name)
	// Hand back a folder for the plan that stays unmade
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Plan{}, err
	}
	path := filepath.Join(dir, hash[len("sha256:"):]+".plan")
	// Hand back a plan file that stays unwritten
	if err := atomicfile.Write(path, data, 0o600); err != nil {
		return Plan{}, err
	}
	policy, err := policyHash(j)
	// Hand back a policy that fails to hash
	if err != nil {
		return Plan{}, err
	}
	return Plan{Source: src, Path: path, Hash: hash, Policy: policy}, nil
}

// policyHash hashes the job's policy as the settings hold it, as sha256:<hex>.
func policyHash(j config.Job) (string, error) {
	data, err := json.Marshal(j)
	// Hand back a policy that fails to encode
	if err != nil {
		return "", err
	}
	return hashData(data), nil
}

// Apply runs the job's apply steps in a second fresh container on the plan's commit with exactly the approved plan
// file, checking its hash and the policy's again, and hands back the returns the apply writes. A failing step hands
// back the returns it wrote all the same. The plan file goes once the apply ran.
func (r *Runner) Apply(ctx context.Context, j config.Job, plan Plan, log io.Writer) ([]Return, error) {
	// Turn away a job that plans alone
	if j.From != config.FromMain || len(j.Apply) == 0 {
		return nil, fmt.Errorf("apply %s: %w", j.Name, ErrPlanOnly)
	}
	policy, err := policyHash(j)
	// Turn away a policy other than the one the plan ran under
	if err != nil || subtle.ConstantTimeCompare([]byte(policy), []byte(plan.Policy)) != 1 {
		return nil, errors.Join(fmt.Errorf("%w: want %s", ErrPolicyChanged, plan.Policy), err)
	}
	src := plan.Source
	data, err := os.ReadFile(plan.Path)
	// Hand back a plan file that fails to read
	if err != nil {
		return nil, err
	}
	// Turn away a plan file other than the approved one
	if subtle.ConstantTimeCompare([]byte(hashData(data)), []byte(plan.Hash)) != 1 {
		return nil, fmt.Errorf("%w: want %s", ErrPlanChanged, plan.Hash)
	}
	p, err := r.prepare(ctx, j, src, log)
	// Hand back a job that fails to prepare
	if err != nil {
		return nil, err
	}
	defer os.Remove(plan.Path)
	files, err := r.phase(ctx, j, src, p, config.ApplyPhase, map[string][]byte{j.PlanFile: data}, fileReturns(j), log)
	var out []Return
	// Hand back the files in the order of their paths
	for _, path := range sortedKeys(files) {
		out = append(out, Return{Path: path, Data: files[path]})
	}
	return out, err
}

// fileReturns lists the files the job hands back, the log apart.
func fileReturns(j config.Job) []string {
	return slices.DeleteFunc(slices.Clone(j.Returns), func(r string) bool { return r == config.ReturnLog })
}

// phase runs one phase of a job in a fresh container, behind a proxy and DNS that reach the phase's hosts alone, and
// hands back the files the container hands back.
func (r *Runner) phase(ctx context.Context, j config.Job, src Source, p prepared, phase string, extra map[string][]byte, returns []string, log io.Writer) (map[string][]byte, error) {
	l, err := limitsOf(j.Limits)
	// Hand back limits the policy holds in another form
	if err != nil {
		return nil, err
	}
	pol := newPolicy(j, phase, p.values)
	px := proxy.New(proxy.Options{
		Policy: pol, Dial: r.o.Dial, Resolver: r.o.Resolver, Log: r.o.Log, Audit: r.o.Audit,
		CA: r.o.CA, Roots: r.o.Roots, MarkerKey: r.o.MarkerKey, Secrets: pol.Secrets,
	})
	defer px.Close()
	d := dns.New(dns.Options{Policy: pol, Upstream: r.o.Upstream, Log: r.o.Log, Audit: r.o.Audit})
	sockets, stop, err := r.o.Transport.Listen(ctx, px.Handle, d.Handle)
	// Hand back sockets that fail to open
	if err != nil {
		return nil, err
	}
	defer func() { _ = stop() }()
	env := r.env(j, p.values)
	var mirror string
	release := func() {}
	// Ready the providers where the runner has a cache
	if r.o.Providers != nil {
		mirror, release, err = r.o.Providers.Mirror(ctx, src, j)
		// Hand back providers that fail to ready
		if err != nil {
			return nil, err
		}
	}
	defer release()
	// Point the tools at the mirror the cache readied
	if mirror != "" {
		env = append(env, providersConfigVar+"="+ProvidersDir+"/"+ProvidersConfig)
	}
	steps := j.Plan
	// Run the apply's own steps in the apply
	if phase == config.ApplyPhase {
		steps = j.Apply
	}
	c := container{
		phase: phase, image: p.image, limits: l, dir: j.Dir, steps: steps, env: env, ca: r.caPEM(),
		extra: extra, returns: returns, sockets: sockets, providers: mirror,
	}
	m := newMasker(log, p.values)
	files, err := c.run(ctx, r.o.Transport, r.o.Repos, src, m)
	return files, errors.Join(err, m.Flush())
}

// env lists a container's variables: the ones that point its tools at the proxy, the bundle that trusts its CA, the
// marker of each secret under its name, and the plain values.
func (r *Runner) env(j config.Job, values map[string]string) []string {
	env := slices.Clone(r.o.Env)
	// Point every trust variable at the bundle
	for _, name := range r.o.Trust {
		env = append(env, name+"="+caBundle)
	}
	// Hand the job each secret's own marker under its name
	for _, s := range j.Secrets {
		pair := s.Name + "=" + standin.Marker(r.o.MarkerKey, s.Name)
		// Name each secret once
		if !slices.Contains(env, pair) {
			env = append(env, pair)
		}
	}
	// Hand the job each plain value
	for _, name := range j.Plain {
		env = append(env, name+"="+values[name])
	}
	return env
}

// caPEM is the proxy's CA certificate in PEM form, empty where the runner has no CA.
func (r *Runner) caPEM() []byte {
	// Hand back nothing where the runner has no CA
	if r.o.CA == nil || len(r.o.CA.Certificate) == 0 {
		return nil
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: r.o.CA.Certificate[0]})
}

// limitsOf reads a job's limits into the form docker run takes.
func limitsOf(l config.JobLimits) (limits, error) {
	d, err := time.ParseDuration(l.Time)
	// Hand back a deadline in another form
	if err != nil {
		return limits{}, err
	}
	mem, err := size.ParseMemory(l.Memory)
	// Hand back memory in another form
	if err != nil {
		return limits{}, err
	}
	return limits{deadline: d, cpus: l.CPUs, memory: mem, pids: l.PIDs}, nil
}

// hashData is the hash of a plan file, as sha256:<hex>.
func hashData(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// sortedKeys lists a map's keys in order.
func sortedKeys[V any](m map[string]V) []string {
	return slices.Sorted(maps.Keys(m))
}

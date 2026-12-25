package job

import (
	"archive/tar"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"
)

// Where a job's container keeps its work.
const (
	// jobUser is the user a job's steps run as, the cage image's own.
	jobUser = "ubuntu"
	// scratch is the folder the job works in, inside the container, which goes with it.
	scratch = "/home/" + jobUser + "/job"
	// caBundle is the bundle that trusts the proxy's CA on top of the system's, which the job's command writes.
	caBundle = scratch + "/o3s/ca.pem"
	// socketsDir is where a job's container finds the sockets of its proxy and DNS.
	socketsDir = "/run/o3s"
	// checkoutDir is the folder of the job's own files that holds the checkout.
	checkoutDir = "src/"
)

// Bounds on what a job's container hands back and how long it takes to go.
const (
	// maxReturned is the most a container's handed-back files may hold together.
	maxReturned = 256 << 20
	// killWait is how long the kill of a container past its deadline may take.
	killWait = 30 * time.Second
)

var (
	// ErrDeadline marks a job's container that ran past its deadline and was killed.
	ErrDeadline = errors.New("the job ran past its deadline")
	// ErrNotAFile marks a return that turned out to be a folder or a link, where a return names one regular file.
	ErrNotAFile = errors.New("a return is a folder or a link, where it names one regular file")
	// errReturned marks a file a container hands back outside what the job hands back.
	errReturned = errors.New("handed back outside the job's returns")
)

// StepError is a step of a job that failed in its container, with the code it exited with.
type StepError struct {
	Phase string
	Code  int
}

// Error names the phase and the code.
func (e *StepError) Error() string {
	return fmt.Sprintf("the job's %s failed with exit code %d", e.Phase, e.Code)
}

// exitCoder is a failure that carries the code a program exited with.
type exitCoder interface {
	ExitCode() int
}

// container is one phase's container: the image it runs, what it takes and what it may hand back.
type container struct {
	phase     string
	image     string
	limits    limits
	dir       string
	steps     []string
	env       []string
	ca        []byte
	extra     map[string][]byte
	returns   []string
	sockets   string
	providers string
}

// limits are a container's bounds in the form docker run takes them.
type limits struct {
	deadline time.Duration
	cpus     int
	memory   int64
	pids     int
}

// args are the docker run arguments of a container under its name: removed once it ends, under its limits, with no
// network, no volume and no restart, its sockets and any providers mounted read-only. It keeps the two capabilities
// that hand the steps to the job's user, the container's own user keeping the bridge to the sockets.
func (c container) args(name string) []string {
	mem := strconv.FormatInt(c.limits.memory>>20, 10) + "m"
	args := []string{
		"run", "--rm", "-i", "--name", name,
		"--network", "none", "--dns", "127.0.0.53", "--dns-search", ".",
		"--cpus", strconv.Itoa(c.limits.cpus), "--memory", mem, "--memory-swap", mem, "--pids-limit", strconv.Itoa(c.limits.pids),
		"--cap-drop", "ALL", "--cap-add", "SETUID", "--cap-add", "SETGID", "--security-opt", "no-new-privileges=true",
		"--mount", "type=bind,src=" + c.sockets + ",dst=" + socketsDir + ",readonly",
	}
	// Mount the providers' mirror where the job has one
	if c.providers != "" {
		args = append(args, "--mount", "type=bind,src="+c.providers+",dst="+ProvidersDir+",readonly")
	}
	return append(args, "--entrypoint", "bash", c.image, entryPath, scratch, jobUser)
}

// run runs the container on the transport with the checkout of the source and the job's own files on its input, its
// log masked on the way to the writer, and hands back the files it hands back. A container past its deadline is
// killed by its name.
func (c container) run(ctx context.Context, t Transport, repos Repos, src Source, log io.Writer) (map[string][]byte, error) {
	name := "o3s-job-" + c.phase + "-" + randomHex()
	dctx, cancel := context.WithTimeout(ctx, c.limits.deadline)
	defer cancel()
	in, inW := io.Pipe()
	out, outW := io.Pipe()
	var g errgroup.Group
	var fed error
	g.Go(func() error {
		fed = c.input(dctx, repos, src, inW)
		_ = inW.CloseWithError(fed)
		return nil
	})
	var files map[string][]byte
	g.Go(func() error {
		var err error
		files, err = c.output(out)
		// Drain what is left, so the container never waits on its output
		_, _ = io.Copy(io.Discard, out)
		return err
	})
	ran := t.Docker(dctx, c.args(name), in, outW, log)
	_ = in.CloseWithError(io.ErrClosedPipe)
	_ = outW.Close()
	handed := g.Wait()
	// Kill a container whose deadline came or whose caller gave up, which a stopped client leaves running
	if dctx.Err() != nil {
		kctx, kcancel := context.WithTimeout(context.WithoutCancel(ctx), killWait)
		defer kcancel()
		_ = t.Docker(kctx, []string{"kill", name}, nil, io.Discard, io.Discard)
		return nil, deadlineOr(ctx, c.limits.deadline)
	}
	// Report input that failed to reach the container, apart from the end it stopped reading at
	if fed != nil && !errors.Is(fed, io.ErrClosedPipe) {
		return nil, fmt.Errorf("hand the job's %s its checkout: %w", c.phase, fed)
	}
	// Report files handed back outside the job's returns
	if handed != nil {
		return nil, handed
	}
	var code exitCoder
	// Report a step that failed with the files it handed back, which hold what it did before it failed
	if errors.As(ran, &code) {
		return files, &StepError{Phase: c.phase, Code: code.ExitCode()}
	}
	// Report a container that failed to run
	if ran != nil {
		return nil, fmt.Errorf("run the job's %s: %w", c.phase, ran)
	}
	return files, nil
}

// deadlineOr names the deadline of a container that ran past it, or the caller's own end.
func deadlineOr(ctx context.Context, d time.Duration) error {
	// Hand back the caller's own end
	if err := ctx.Err(); err != nil {
		return err
	}
	return fmt.Errorf("%w of %s", ErrDeadline, d)
}

// randomHex is a short random name part.
func randomHex() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// input writes the container's input as one tar stream: the checkout of the source below src/, the extra files in it,
// and the job's own files below o3s/.
func (c container) input(ctx context.Context, repos Repos, src Source, w io.Writer) error {
	tw := tar.NewWriter(w)
	archive, archiveW := io.Pipe()
	go func() { _ = archiveW.CloseWithError(repos.Archive(ctx, src, checkoutDir, archiveW)) }()
	tr := tar.NewReader(archive)
	// Copy every entry of the checkout
	for {
		h, err := tr.Next()
		// Stop at the checkout's end
		if errors.Is(err, io.EOF) {
			break
		}
		// Hand back a checkout that fails to read
		if err != nil {
			_ = archive.CloseWithError(err)
			return err
		}
		// Hand back an entry that fails to copy
		if err := copyEntry(tw, h, tr); err != nil {
			_ = archive.CloseWithError(err)
			return err
		}
	}
	own := map[string][]byte{
		"o3s/dir":     []byte(c.workDir()),
		"o3s/env":     nulList(c.env),
		"o3s/steps":   nulList(c.steps),
		"o3s/returns": nulList(c.returns),
		"o3s/ca.crt":  c.ca,
	}
	// Place each extra file in the checkout
	for path, data := range c.extra {
		own[checkoutDir+path] = data
	}
	// Write the job's own files in the order of their names
	for _, name := range sortedKeys(own) {
		// Hand back a file that fails to write
		if err := writeFile(tw, name, own[name]); err != nil {
			return err
		}
	}
	return tw.Close()
}

// workDir is the folder of the checkout the steps run in, the checkout's root where the job names none.
func (c container) workDir() string {
	// Run the steps in the checkout's root where the job names no folder
	if c.dir == "" {
		return "."
	}
	return c.dir
}

// copyEntry copies one entry of a tar stream to another.
func copyEntry(tw *tar.Writer, h *tar.Header, r io.Reader) error {
	// Hand back a header that fails to write
	if err := tw.WriteHeader(h); err != nil {
		return err
	}
	_, err := io.Copy(tw, r)
	return err
}

// writeFile writes one file to a tar stream, readable by the job alone.
func writeFile(tw *tar.Writer, name string, data []byte) error {
	// Hand back a header that fails to write
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(data)), Typeflag: tar.TypeReg, ModTime: time.Unix(0, 0)}); err != nil {
		return err
	}
	_, err := tw.Write(data)
	return err
}

// nulList writes a list with each entry ended by a NUL, which no entry holds.
func nulList(list []string) []byte {
	var b strings.Builder
	// Write each entry with its end
	for _, entry := range list {
		b.WriteString(entry)
		b.WriteByte(0)
	}
	return []byte(b.String())
}

// output reads the files a container hands back, each a file of the job's returns, once, within the bound.
func (c container) output(r io.Reader) (map[string][]byte, error) {
	files := map[string][]byte{}
	tr := tar.NewReader(r)
	var total int64
	// Read every entry
	for {
		h, err := tr.Next()
		// Stop at the stream's end
		if errors.Is(err, io.EOF) {
			return files, nil
		}
		// Hand back a stream that fails to read
		if err != nil {
			return nil, fmt.Errorf("read what the job's %s handed back: %w", c.phase, err)
		}
		name := strings.TrimSuffix(h.Name, "/")
		// Turn away an entry outside the returns, or one handed back twice
		if !fs.ValidPath(name) || !slices.Contains(c.returns, name) || files[name] != nil {
			return nil, fmt.Errorf("the job's %s handed back %s, %w", c.phase, name, errReturned)
		}
		// Turn away a return that turned out to be a folder or a link
		if h.Typeflag != tar.TypeReg {
			return nil, fmt.Errorf("the job's %s handed back %s: %w", c.phase, name, ErrNotAFile)
		}
		total += h.Size
		// Turn away files past the bound
		if total > maxReturned {
			return nil, fmt.Errorf("the job's %s handed back more than %d MiB", c.phase, maxReturned>>20)
		}
		data, err := io.ReadAll(tr)
		// Hand back a file cut short
		if err != nil {
			return nil, err
		}
		files[name] = data
	}
}

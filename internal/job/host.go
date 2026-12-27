//go:build unix

package job

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"

	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// Host is the transport of a home on the host: its jobs run on the host's own Docker, and reach the proxy and DNS
// through sockets in a folder of the host.
type Host struct {
	// DockerCLI is the docker CLI, the one on PATH where empty.
	DockerCLI string
	// DevcontainerCLI is the devcontainer CLI that builds a job's image, the one on PATH where empty.
	DevcontainerCLI string
	// Sockets is the folder each job's own folder of sockets is made in, the system's temporary folder where empty.
	Sockets string
}

// Docker runs the docker CLI on the host with the arguments and streams given.
func (h Host) Docker(ctx context.Context, args []string, in io.Reader, out, errOut io.Writer) error {
	cmd := exec.CommandContext(ctx, orName(h.DockerCLI, "docker"), args...) //nolint:gosec // o3s runs the docker CLI with the arguments it builds itself
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, errOut
	return cmd.Run()
}

// Build writes the image's files into a folder of their own and builds the image from it with the devcontainer CLI,
// tagged as the image names it. The folder goes once the build ends.
func (h Host) Build(ctx context.Context, image Image, log io.Writer) error {
	dir, err := os.MkdirTemp("", "o3s-job-image-")
	// Hand back a folder that stays unmade
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	// Write every file of the image
	for name, data := range image.Files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		// Hand back a file that stays unwritten, or its folder unmade
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			return err
		}
		// Hand back a file that stays unwritten
		if err := os.WriteFile(path, data, 0o644); err != nil { //nolint:gosec // the image's files are for the builder to read
			return err
		}
	}
	cmd := exec.CommandContext(ctx, orName(h.DevcontainerCLI, "devcontainer"), "build", "--workspace-folder", dir, "--image-name", image.Tag) //nolint:gosec // o3s runs the devcontainer CLI with the arguments it builds itself
	cmd.Stdout, cmd.Stderr = log, log
	return cmd.Run()
}

// Listen offers the proxy and DNS as sockets in a folder of their own, until the stop it hands back takes the folder
// away.
func (h Host) Listen(ctx context.Context, proxy, dns relay.Handler) (string, func() error, error) {
	dir, err := os.MkdirTemp(h.Sockets, "job-")
	// Hand back a folder that stays unmade
	if err != nil {
		return "", nil, err
	}
	r := relay.New(relay.Unix{Dir: dir})
	_ = r.Handle(relay.Proxy, proxy)
	_ = r.Handle(relay.DNS, dns)
	ctx, cancel := context.WithCancel(ctx)
	served := make(chan error, 1)
	go func() { served <- r.Serve(ctx) }()
	// Go on once both sockets listen, or hand back the socket that fails to
	select {
	case <-r.Listening():
	case err := <-served:
		cancel()
		return "", nil, errors.Join(err, os.RemoveAll(dir))
	}
	var once sync.Once
	var stopped error
	stop := func() error {
		once.Do(func() {
			cancel()
			stopped = errors.Join(<-served, os.RemoveAll(dir))
		})
		return stopped
	}
	return dir, stop, nil
}

// Share hands back the folder as it is, since the host's Docker reaches the host's folders where they lie.
func (Host) Share(_ context.Context, dir string) (string, error) {
	return dir, nil
}

// orName hands back a program's path, or its name to find on PATH where the path is empty.
func orName(path, name string) string {
	// Find the program on PATH where no path is given
	if path == "" {
		return name
	}
	return path
}

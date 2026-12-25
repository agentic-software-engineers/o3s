package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/jobcall"
	"github.com/agentic-software-engineers/o3s/internal/project"
	"github.com/agentic-software-engineers/o3s/internal/relay"
)

// errJobUsage reports a command line outside the job command's.
var errJobUsage = errors.New("usage: " + jobcall.Program + " run [-sockets DIR] NAME")

// jobCommand runs the job command the arguments name, and hands back its exit status.
func jobCommand(ctx context.Context, args []string, out, errOut io.Writer) int {
	code, err := runJob(ctx, args, out, errOut)
	// Report the failure that ended the job's call
	if err != nil {
		fmt.Fprintln(errOut, jobcall.Program+":", err)
	}
	return code
}

// runJob asks the host for the job the arguments name at the checkout's commit, its log going to the output, its
// returns into the checkout, and hands back the job's exit code.
func runJob(ctx context.Context, args []string, out, errOut io.Writer) (int, error) {
	// Turn away a command other than run
	if len(args) == 0 || args[0] != "run" {
		return 2, errJobUsage
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	fs.SetOutput(errOut)
	sockets := fs.String("sockets", defaultSockets, "the folder that holds the host's sockets")
	// Turn away flags that fail to parse, or a call that names no single job
	if err := fs.Parse(args[1:]); err != nil || fs.NArg() != 1 {
		return 2, errJobUsage
	}
	top, err := gitLine(ctx, "rev-parse", "--show-toplevel")
	// Hand back a folder outside a checkout
	if err != nil {
		return 1, err
	}
	commit, err := gitLine(ctx, "rev-parse", "HEAD")
	// Hand back a checkout without a commit
	if err != nil {
		return 1, err
	}
	origin, err := gitLine(ctx, "remote", "get-url", "origin")
	// Hand back a checkout without an origin
	if err != nil {
		return 1, err
	}
	repo, err := project.Parse(origin)
	// Hand back an origin in another shape
	if err != nil {
		return 1, err
	}
	bundle, size, err := bundled(ctx)
	// Hand back a commit that fails to bundle
	if err != nil {
		return 1, err
	}
	defer bundle.Close()
	conn, err := relay.Unix{Dir: *sockets}.Dial(ctx, relay.Job)
	// Hand back a host out of reach
	if err != nil {
		return 1, err
	}
	defer conn.Close()
	root, err := os.OpenRoot(top)
	// Hand back a checkout that fails to open
	if err != nil {
		return 1, err
	}
	defer root.Close()
	a := jobcall.Ask{Job: fs.Arg(0), Project: repo.Short(), Commit: commit, Size: size}
	return jobcall.Call(ctx, conn, a, bundle, out, root)
}

// gitLine runs git with the arguments and hands back the one line it prints.
func gitLine(ctx context.Context, args ...string) (string, error) {
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	// Hand back a call git turns away, in git's words
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(out)), nil
}

// bundled writes a bundle of the checkout's HEAD to a file of its own, which goes once it is read, and hands back the
// file at its start with its size.
func bundled(ctx context.Context) (*os.File, int64, error) {
	dir, err := os.MkdirTemp("", "o3s-job-")
	// Hand back a folder that stays unmade
	if err != nil {
		return nil, 0, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "head.bundle")
	// Hand back a commit git fails to bundle
	if _, err := gitLine(ctx, "bundle", "create", "-q", path, "HEAD"); err != nil {
		return nil, 0, err
	}
	f, err := os.Open(path)
	// Hand back a bundle that fails to open
	if err != nil {
		return nil, 0, err
	}
	info, err := f.Stat()
	// Hand back a bundle whose size stays unknown
	if err != nil {
		_ = f.Close()
		return nil, 0, err
	}
	return f, info.Size(), nil
}

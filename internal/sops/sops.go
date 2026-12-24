// Package sops runs the pinned SOPS release on the host, where the age keys stay, to encrypt values into SOPS files and
// to open them again, each run in a scratch folder of its own.
package sops

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/fetch"
	"github.com/agentic-software-engineers/o3s/internal/paths"
)

// pin holds the pinned release, one NAME=value line.
//
//go:embed sops.env
var pin string

// Version is the pinned SOPS release.
func Version() string {
	// Take the line that names the version
	for line := range strings.Lines(pin) {
		// Read the version past the comments
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "SOPS_VERSION="); ok {
			return v
		}
	}
	return ""
}

// Tool encrypts values into SOPS files and opens them again. Each call takes a file's name, whose extension names its
// format, and its content, and hands back the new content, so a file can live wherever its caller keeps it.
type Tool interface {
	// Encrypt encrypts a new document to an age recipient.
	Encrypt(ctx context.Context, name string, plain []byte, recipient string) ([]byte, error)
	// Set sets one top-level key of an encrypted document, opening it with an age key file.
	Set(ctx context.Context, name string, doc []byte, keyFile, key, value string) ([]byte, error)
	// Decrypt opens an encrypted document with an age key file, and hands back its content as a JSON document.
	Decrypt(ctx context.Context, name string, doc []byte, keyFile string) ([]byte, error)
}

// Binary is the SOPS binary at a path on the host.
type Binary struct {
	Path string
}

// releases is where the SOPS releases live, the environment's choice for a mirror or a test.
func releases() string {
	// Take the address the environment names
	if b := os.Getenv("O3S_SOPS_RELEASES_URL"); b != "" {
		return strings.TrimSuffix(b, "/")
	}
	return "https://github.com/getsops/sops/releases/download"
}

// Asset names the release's binary for a system and architecture, as the release publishes it.
func Asset(version, goos, goarch string) string {
	// Name the Windows binary by its architecture alone
	if goos == "windows" {
		return "sops-v" + version + "." + goarch + ".exe"
	}
	return "sops-v" + version + "." + goos + "." + goarch
}

// Checksums names the release's list of checksums.
func Checksums(version string) string {
	return "sops-v" + version + ".checksums.txt"
}

// Ensure hands back the pinned SOPS binary in o3s's data folder, downloading it the first time and checking it against
// the checksum its release publishes.
func Ensure(ctx context.Context) (Binary, error) {
	version := Version()
	asset := Asset(version, runtime.GOOS, runtime.GOARCH)
	dir := filepath.Join(paths.Data(), "sops", version)
	file := filepath.Join(dir, asset)
	// Take the binary downloaded before
	if _, err := os.Stat(file); err == nil {
		return Binary{Path: file}, nil
	}
	url := releases() + "/v" + version + "/"
	sum, err := fetch.ChecksumOf(ctx, url+Checksums(version), asset)
	// Hand back a release whose checksums are out of reach
	if err != nil {
		return Binary{}, err
	}
	// Hand back a folder that fails to appear
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Binary{}, err
	}
	tmp := file + ".part"
	// Hand back a download that fails or differs from its checksum
	if err := fetch.File(ctx, url+asset, sum, tmp); err != nil {
		return Binary{}, err
	}
	// Hand back a binary that stays unrunnable
	if err := os.Chmod(tmp, 0o700); err != nil { //nolint:gosec // the binary runs for its owner alone
		return Binary{}, err
	}
	return Binary{Path: file}, os.Rename(tmp, file)
}

// Encrypt encrypts a new document to an age recipient, reading it on stdin under the file's name.
func (b Binary) Encrypt(ctx context.Context, name string, plain []byte, recipient string) ([]byte, error) {
	return b.run(ctx, "", plain, "encrypt", "--age", recipient, "--filename-override", filepath.Base(name))
}

// Set sets one top-level key of an encrypted document, the value read on stdin so it stays out of the process list.
func (b Binary) Set(ctx context.Context, name string, doc []byte, keyFile, key, value string) ([]byte, error) {
	scratch, err := os.MkdirTemp("", "o3s-sops-")
	// Hand back a scratch folder that fails to appear
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)
	file := filepath.Join(scratch, filepath.Base(name))
	// Hand back a document that fails to land in the scratch folder
	if err := os.WriteFile(file, doc, 0o600); err != nil {
		return nil, err
	}
	// Hand back a document SOPS fails to set the key in
	if _, err := b.run(ctx, keyFile, []byte(jsonString(value)), "set", "--value-stdin", file, "["+jsonString(key)+"]"); err != nil {
		return nil, err
	}
	return os.ReadFile(file)
}

// Decrypt opens an encrypted document with an age key file, reading it on stdin under the file's name, and hands back
// its content as a JSON document whatever the file's format.
func (b Binary) Decrypt(ctx context.Context, name string, doc []byte, keyFile string) ([]byte, error) {
	return b.run(ctx, keyFile, doc, "decrypt", "--filename-override", filepath.Base(name), "--output-type", "json")
}

// run runs SOPS in a scratch folder of its own, so no settings file around the caller reaches it, with the age key file
// as its sole key and every other SOPS setting of the environment left out.
func (b Binary) run(ctx context.Context, keyFile string, stdin []byte, args ...string) ([]byte, error) {
	scratch, err := os.MkdirTemp("", "o3s-sops-")
	// Hand back a scratch folder that fails to appear
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)
	run := exec.CommandContext(ctx, b.Path, args...) //nolint:gosec // o3s runs the SOPS release it pinned, with the arguments it builds itself
	run.Dir = scratch
	run.Env = environment(keyFile)
	run.Stdin = bytes.NewReader(stdin)
	var out, stderr bytes.Buffer
	run.Stdout, run.Stderr = &out, &stderr
	// Hand back a run that fails, with what SOPS said
	if err := run.Run(); err != nil {
		return nil, errors.Join(fmt.Errorf("sops %s: %w", args[0], err), errors.New(strings.TrimSpace(stderr.String())))
	}
	return out.Bytes(), nil
}

// environment is the caller's environment without SOPS's own settings, and with the age key file where one opens the
// document.
func environment(keyFile string) []string {
	var env []string
	// Keep every variable but SOPS's own
	for _, v := range os.Environ() {
		// Leave out a SOPS setting, so no other key or service takes part
		if !strings.HasPrefix(v, "SOPS_") {
			env = append(env, v)
		}
	}
	// Name the key file that opens the document
	if keyFile != "" {
		env = append(env, "SOPS_AGE_KEY_FILE="+keyFile)
	}
	return env
}

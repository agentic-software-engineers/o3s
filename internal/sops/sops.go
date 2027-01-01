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
	"path"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/agentic-software-engineers/o3s/internal/fetch"
	"github.com/agentic-software-engineers/o3s/internal/paths"
)

// ErrUnpinned marks a system the pins name no SOPS binary for.
var ErrUnpinned = errors.New("no pinned SOPS binary")

// pinned holds the pinned release, and each system's binary with its checksum, one NAME=value per line.
//
//go:embed sops.env
var pinned string

// releases is where the SOPS releases live.
const releases = "https://github.com/getsops/sops/releases/download"

// Pins reads the pinned release, and each system's binary with its checksum, past comments and blank lines.
func Pins() map[string]string {
	pins := map[string]string{}
	// Take every line that names a pin
	for line := range strings.Lines(pinned) {
		name, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		// Keep the lines that name a pin
		if ok && !strings.HasPrefix(name, "#") {
			pins[name] = value
		}
	}
	return pins
}

// Version is the pinned SOPS release.
func Version() string {
	return Pins()["SOPS_VERSION"]
}

// PinName is the name the pins give a system's binary, its checksum under the same name with _SHA256 after it.
func PinName(goos, goarch string) string {
	return "SOPS_" + strings.ToUpper(goos) + "_" + strings.ToUpper(goarch)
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
// the checksum o3s pins for it.
func Ensure(ctx context.Context) (Binary, error) {
	pins := Pins()
	name := PinName(runtime.GOOS, runtime.GOARCH)
	asset, sum := pins[name], pins[name+"_SHA256"]
	// Turn away a system the pins name no binary for
	if asset == "" || sum == "" {
		return Binary{}, fmt.Errorf("%w for %s/%s", ErrUnpinned, runtime.GOOS, runtime.GOARCH)
	}
	return ensure(ctx, releases+"/v"+Version()+"/"+asset, sum)
}

// ensure hands back the binary at a release's address in o3s's data folder, downloading it the first time and checking
// it against the pinned checksum.
func ensure(ctx context.Context, url, sum string) (Binary, error) {
	dir := filepath.Join(paths.Data(), "sops", Version())
	file := filepath.Join(dir, path.Base(url))
	// Take the binary downloaded before
	if _, err := os.Stat(file); err == nil {
		return Binary{Path: file}, nil
	}
	// Hand back a folder that fails to appear
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Binary{}, err
	}
	tmp := file + ".part"
	// Hand back a download that fails or differs from its checksum
	if err := fetch.File(ctx, url, sum, tmp); err != nil {
		return Binary{}, err
	}
	// Hand back a binary that stays unrunnable
	if err := os.Chmod(tmp, 0o700); err != nil { //nolint:gosec // the binary runs for its owner alone
		return Binary{}, err
	}
	return Binary{Path: file}, os.Rename(tmp, file)
}

// Tool encrypts values into SOPS files and opens them again. Each call takes a file's name, whose extension names its
// format, and its content, and hands back the new content, so a file can live wherever its caller keeps it.
type Tool interface {
	// Encrypt encrypts a new document to an age recipient.
	Encrypt(ctx context.Context, name string, plain []byte, recipient string) ([]byte, error)
	// Decrypt opens an encrypted document with an age key, given by its private half, and hands back its content as a
	// JSON document.
	Decrypt(ctx context.Context, name string, doc []byte, identity string) ([]byte, error)
}

// Ensured is the pinned SOPS release on the host, fetched and checked by Ensure on the first call that needs it.
type Ensured struct{}

// Encrypt encrypts a new document to an age recipient with the pinned release.
func (Ensured) Encrypt(ctx context.Context, name string, plain []byte, recipient string) ([]byte, error) {
	b, err := Ensure(ctx)
	// Hand back a release out of reach
	if err != nil {
		return nil, err
	}
	return b.Encrypt(ctx, name, plain, recipient)
}

// Decrypt opens an encrypted document with an age key with the pinned release.
func (Ensured) Decrypt(ctx context.Context, name string, doc []byte, identity string) ([]byte, error) {
	b, err := Ensure(ctx)
	// Hand back a release out of reach
	if err != nil {
		return nil, err
	}
	return b.Decrypt(ctx, name, doc, identity)
}

// Binary is the SOPS binary at a path on the host.
type Binary struct {
	Path string
}

// Encrypt encrypts a new document to an age recipient, reading it on stdin under the file's name.
func (b Binary) Encrypt(ctx context.Context, name string, plain []byte, recipient string) ([]byte, error) {
	return b.run(ctx, "", plain, "encrypt", "--age", recipient, "--filename-override", filepath.Base(name))
}

// Decrypt opens an encrypted document with an age key, reading it on stdin under the file's name, and hands back its
// content as a JSON document whatever the file's format.
func (b Binary) Decrypt(ctx context.Context, name string, doc []byte, identity string) ([]byte, error) {
	return b.run(ctx, identity, doc, "decrypt", "--filename-override", filepath.Base(name), "--output-type", "json")
}

// run runs SOPS in a scratch folder of its own with an empty settings file, so no settings file around the folder
// reaches it, and with an environment that points every folder SOPS looks for keys in at the scratch folder, so the age
// key is its sole key.
func (b Binary) run(ctx context.Context, identity string, stdin []byte, args ...string) ([]byte, error) {
	scratch, err := os.MkdirTemp("", "o3s-sops-")
	// Hand back a scratch folder that fails to appear
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)
	settings := filepath.Join(scratch, "settings.yaml")
	// Hand back a settings file that fails to appear
	if err := os.WriteFile(settings, nil, 0o600); err != nil {
		return nil, err
	}
	run := exec.CommandContext(ctx, b.Path, append([]string{"--config", settings}, args...)...) //nolint:gosec // o3s runs the SOPS release it pinned, with the arguments it builds itself
	run.Dir = scratch
	run.Env = environment(scratch, identity)
	run.Stdin = bytes.NewReader(stdin)
	var out, stderr bytes.Buffer
	run.Stdout, run.Stderr = &out, &stderr
	// Hand back a run that fails, with what SOPS said
	if err := run.Run(); err != nil {
		return nil, errors.Join(fmt.Errorf("sops %s: %w", args[0], err), errors.New(strings.TrimSpace(stderr.String())))
	}
	return out.Bytes(), nil
}

// environment is the environment SOPS runs in, built from nothing: the user's folders all at the scratch folder, and
// the age key where one opens the document, which reaches SOPS alone and no disk.
func environment(scratch, identity string) []string {
	env := []string{"HOME=" + scratch, "XDG_CONFIG_HOME=" + scratch}
	// Point the folders Windows names for the user at the scratch folder as well
	if runtime.GOOS == "windows" {
		env = append(env, "APPDATA="+scratch, "USERPROFILE="+scratch)
	}
	// Hand over the key that opens the document
	if identity != "" {
		env = append(env, "SOPS_AGE_KEY="+identity)
	}
	return env
}

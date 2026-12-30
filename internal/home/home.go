// Package home makes a folder into an o3s home.
package home

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/tailscale/hujson"

	"github.com/agentic-software-engineers/o3s/internal/atomicfile"
	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/release"
	"github.com/agentic-software-engineers/o3s/internal/secrets"
	"github.com/agentic-software-engineers/o3s/schema"
)

// ErrExists marks a folder that already holds a home.
var ErrExists = errors.New("already belongs to an o3s home")

// stackDir is where a home keeps its stack, the dev container tooling's own folder.
const stackDir = ".devcontainer"

// Version is the version of the running binary, whose release tag the stack's own images take.
var Version = "dev"

// Executable is the running binary's own path, which a release writes as the stack's start hook.
var Executable string

// startHook is the start hook the shipped config names, which a release replaces with its own path.
const startHook = `"initializeCommand": "o3s init"`

// Digests are the digests of the images a release binary was built with, by image.
var Digests map[string]string

// Cage is the pin of the cage image the binary carries, which a release writes in place of the latest cage.
var Cage = embeddedCage()

// embeddedCage reads the cage pin the binary carries, whose form its own test keeps.
func embeddedCage() release.Pin {
	p, _ := release.Cage()
	return p
}

// tools are the images the stack's services hand the cage its own tools from, which take each release's tag.
var tools = []string{release.BridgeImage, release.NRIImage}

// Init writes a new home into a folder, its stack for the home's VM where it runs in one, and hands back the paths it
// wrote.
func Init(dir string, inVM bool) ([]string, error) {
	// Turn away a folder that already holds a home, before anything is written
	for _, name := range []string{config.File, stackDir} {
		// Name the first part of a home the folder holds
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return nil, fmt.Errorf("%s %w", filepath.Join(dir, name), ErrExists)
		}
	}
	settings := config.New()
	// Hand back settings that stay unwritten
	if err := settings.Save(dir); err != nil {
		return nil, err
	}
	written := []string{filepath.Join(dir, config.File)}
	files, err := stack(inVM)
	// Hand back a stack the binary fails to hand over
	if err != nil {
		return written, err
	}
	// Write every file of the stack
	for _, f := range files {
		target := filepath.Join(dir, stackDir, filepath.FromSlash(f.path))
		// Hand back a file that stays unwritten
		if err := writeFile(target, f.data); err != nil {
			return written, err
		}
		written = append(written, target)
	}
	return written, nil
}

// file is one file of the stack, its path inside the stack folder.
type file struct {
	path string
	data []byte
}

// stack hands back every file of the stack a home holds, its config free of features and the settings schema the
// schema package publishes beside it, sorted by path, its start hook the one where the stack runs.
func stack(inVM bool) ([]file, error) {
	var stack []file
	err := fs.WalkDir(files, source, func(path string, d fs.DirEntry, err error) error {
		// Hand back a walk that fails, and take folders as they come with their files
		if err != nil || d.IsDir() {
			return err
		}
		data, err := files.ReadFile(path)
		// Hand back a file the binary fails to hand over
		if err != nil {
			return err
		}
		// Start the config free of features, the way a home starts free of hosts, and the binary as its start hook
		if d.Name() == configFile {
			data, err = withoutFeatures(data)
			// Hand back a config that fails to edit
			if err != nil {
				return err
			}
			data = hooked(data, inVM)
		}
		// Run the images of the release the binary belongs to
		if d.Name() == "compose.yaml" {
			data = pinned(data)
		}
		stack = append(stack, file{path: strings.TrimPrefix(path, source+"/"), data: data})
		return nil
	})
	// Hand back a stack that fails to walk
	if err != nil {
		return nil, err
	}
	stack = append(stack, file{path: schema.Settings, data: Schema()})
	slices.SortFunc(stack, func(a, b file) int { return strings.Compare(a.path, b.path) })
	return stack, nil
}

// hooked names the release binary's own path as the start hook, so the editor finds it whatever its PATH holds. A stack
// in the home's VM keeps the plain command, since its hook runs in the VM, which holds an o3s of its own on every PATH.
func hooked(config []byte, inVM bool) []byte {
	// Keep the plain command in the home's VM, and for a build that lacks a release
	if inVM || !release.IsRelease(Version) || Executable == "" {
		return config
	}
	path, _ := json.Marshal(Executable)
	return bytes.Replace(config, []byte(startHook), []byte(`"initializeCommand": [`+string(path)+`, "init"]`), 1)
}

// Exists reports whether a folder holds an o3s home, its settings or its stack.
func Exists(dir string) bool {
	// Look for either part of a home
	for _, name := range []string{config.File, stackDir} {
		// Report the first part the folder holds
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return true
		}
	}
	return false
}

// Workspace is a home's VS Code workspace, named after its folder so each window title names its home.
func Workspace(dir string) string {
	return filepath.Join(dir, filepath.Base(dir)+".code-workspace")
}

// Seed writes the files a home needs and lacks, its settings and its workspace named after the folder, and hands back what it wrote.
func Seed(dir string) ([]string, error) {
	var written []string
	settings := filepath.Join(dir, config.File)
	// Start settings a home lost with the ones a new home gets
	if _, err := os.Stat(settings); errors.Is(err, fs.ErrNotExist) {
		c := config.New()
		// Hand back settings that stay unwritten
		if err := c.Save(dir); err != nil {
			return written, err
		}
		written = append(written, settings)
	}
	workspace := Workspace(dir)
	// Start the workspace from its template where the home lacks one
	if _, err := os.Stat(workspace); errors.Is(err, fs.ErrNotExist) {
		data, err := files.ReadFile("templates/o3s.code-workspace")
		// Hand back a template the binary fails to hand over
		if err != nil {
			return written, err
		}
		// Hand back a workspace that stays unwritten
		if err := writeFile(workspace, data); err != nil {
			return written, err
		}
		written = append(written, workspace)
	}
	return written, nil
}

// pinned writes the cage at the version and digest the binary carries, and tags the cage's tools with the binary's
// release and the digests it carries. Any other build keeps the latest of each.
func pinned(compose []byte) []byte {
	// Name every image by its ref
	for _, image := range append([]string{release.CageImage}, tools...) {
		compose = bytes.ReplaceAll(compose, []byte(image+":latest"), []byte(ImageRef(image)))
	}
	return compose
}

// ImageRef is the ref the stack names an image by: the cage at the version and digest the binary carries, and a tool
// at the binary's release with the digest it built. A build outside every release, or a cage awaiting its first pin,
// keeps the latest.
func ImageRef(image string) string {
	latest := image + ":latest"
	// Keep latest for a build that lacks a release
	if !release.IsRelease(Version) {
		return latest
	}
	// Pin the cage at its own version where the binary carries one
	if image == release.CageImage {
		// Keep the latest cage while the binary carries no pin
		if !Cage.Set() {
			return latest
		}
		return Cage.Ref()
	}
	ref := image + ":" + Version
	// Pin the image to the digest the release built
	if d := Digests[image]; digest.MatchString(d) {
		ref += "@" + d
	}
	return ref
}

// digest matches a well-formed image digest.
var digest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// writeFile writes a file of the stack in a single step, with the folders it needs.
func writeFile(path string, data []byte) error {
	// Hand back folders that stay uncreated
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // the stack's folders are read by the containers
		return err
	}
	return atomicfile.Write(path, data, 0o644)
}

// withoutFeatures empties a config's features and keeps everything else.
func withoutFeatures(data []byte) ([]byte, error) {
	v, err := hujson.Parse(data)
	// Hand back a config that fails to parse as JSON with comments
	if err != nil {
		return nil, err
	}
	// Hand back a config whose features stay as they were
	if err := v.Patch([]byte(`[{"op": "replace", "path": "/features", "value": {}}]`)); err != nil {
		return nil, err
	}
	return v.Pack(), nil
}

// SeedSecrets starts the secrets file from its template where the user lacks one, kept where the secrets stay.
func SeedSecrets(path string) (bool, error) {
	data, err := files.ReadFile("templates/secrets.env")
	// Hand back a template the binary fails to hand over
	if err != nil {
		return false, err
	}
	return secrets.Seed(path, data)
}

// Holds reports the first of the host's folders a home would hold, which the cage would then see.
func Holds(dir string, folders ...string) (string, bool) {
	// Look at every folder of the host
	for _, f := range folders {
		rel, err := filepath.Rel(dir, f)
		// Name a folder at or below the home
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return f, true
		}
	}
	return "", false
}

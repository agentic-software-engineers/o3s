package images

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// module is the path of the module the hash tests build their images from.
const module = fixture.Host + "/module"

// arch is the architecture the hash tests build their images for.
const arch = "amd64"

// aModule writes a module with an image that builds a command from the package it imports, beside a package the
// command leaves out, an image that copies a script, and the files a VM build copies, and hands back its root.
func aModule(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"go.mod":                     "module " + module + "\n\ngo 1.27\n",
		"go.sum":                     "",
		"cmd/tool/main.go":           "package main\n\nimport \"" + module + "/internal/used\"\n\nfunc main() { used.Run() }\n",
		"internal/used/used.go":      "package used\n\n// Run runs the tool.\nfunc Run() {}\n",
		"internal/used/used_test.go": "package used\n",
		"internal/unused/unused.go":  "package unused\n",
		"images/tool/Dockerfile": "FROM golang AS build\nCOPY go.mod go.sum ./\nCOPY cmd/tool ./cmd/tool\n" +
			"COPY internal ./internal\nRUN CGO_ENABLED=0 go build -o /out/tool ./cmd/tool\n" +
			"FROM scratch\nCOPY --from=build /out/tool /tool\n",
		"images/plain/Dockerfile": "FROM ubuntu\nCOPY images/plain/script.sh /script.sh\n",
		"images/plain/script.sh":  "echo ready\n",
		"images/build.sh":         "docker build\n",
		"vm/build.sh":             "echo build\n",
		"vm/rootfs/etc/example":   "example\n",
	}
	// Write every file of the module
	for name, content := range files {
		path := filepath.Join(root, name)
		// Stop when a folder stays unmade
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatalf("Setup: make %s = %v", filepath.Dir(path), err)
		}
		// Stop when a file stays unwritten
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("Setup: write %s = %v", path, err)
		}
	}
	return root
}

// aVM is a VM image of the module, built from its vm folder with the tool and the images it holds.
var aVM = machine{name: "vm", files: []string{"vm"}, command: "./cmd/tool", images: []string{"plain", "tool"}}

// hashOf hands back the hash of the named image in the module for the architecture.
func hashOf(t *testing.T, root, name, arch string) string {
	t.Helper()
	var sum string
	var err error
	// Hash the VM the module holds by its own definition, and every other image by its Dockerfile
	if name == aVM.name {
		var in inputs
		in, err = aVM.inputs(root, arch)
		// Hash the VM whose inputs list
		if err == nil {
			sum, err = in.digest(root, version)
		}
	} else {
		sum, err = Hash(root, name, arch)
	}
	// Stop when the image fails to hash
	if err != nil {
		t.Fatalf("Setup: hash %s = %v", name, err)
	}
	return sum
}

// change appends a line to a file of the module.
func change(t *testing.T, root, name string) {
	t.Helper()
	path := filepath.Join(root, name)
	data, err := os.ReadFile(path)
	// Stop when the file stays unread
	if err != nil {
		t.Fatalf("Setup: read %s = %v", path, err)
	}
	// Stop when the file stays unchanged
	if err := os.WriteFile(path, append(data, "// changed\n"...), 0o600); err != nil { //nolint:gosec // the test writes into the module it made
		t.Fatalf("Setup: write %s = %v", path, err)
	}
}

// A new version makes a new hash for every image, so a bump rebuilds them all.
func TestANewVersionChangesEveryHash(t *testing.T) {
	root := aModule(t)
	images := []struct {
		name string
		list func() (inputs, error)
	}{
		{"plain", func() (inputs, error) { return imageInputs(root, "plain", arch) }},
		{"tool", func() (inputs, error) { return imageInputs(root, "tool", arch) }},
		{aVM.name, func() (inputs, error) { return aVM.inputs(root, arch) }},
	}

	// Hash each image at the version and at the next one
	for _, image := range images {
		in, err := image.list()
		// Stop when the image's inputs stay unlisted
		if err != nil {
			t.Fatalf("Setup: list %s = %v", image.name, err)
		}
		before, errBefore := in.digest(root, version)
		after, errAfter := in.digest(root, version+".next")

		// Report a hash the version leaves the same
		if errBefore != nil || errAfter != nil || after == before {
			t.Errorf("%s hash at a new version = %s, %v, want other than %s, %v", image.name, after, errAfter, before, errBefore)
		}
	}
}

// An image's hash changes with a source file its command's build reads.
func TestAnImageHashChangesWithAFileItsCommandReads(t *testing.T) {
	root := aModule(t)
	before := hashOf(t, root, "tool", arch)

	change(t, root, "internal/used/used.go")
	after := hashOf(t, root, "tool", arch)

	// Report a hash that stays the same
	if after == before {
		t.Errorf("Hash after a change to an imported package = %s, want a new hash", after)
	}
}

// An image's hash holds across a change to a file its command's build leaves unread, though the Dockerfile copies it.
func TestAnImageHashHoldsAcrossAFileItsCommandLeavesUnread(t *testing.T) {
	root := aModule(t)
	before := hashOf(t, root, "tool", arch)

	change(t, root, "internal/unused/unused.go")
	change(t, root, "internal/used/used_test.go")
	after := hashOf(t, root, "tool", arch)

	// Report a hash that moves
	if after != before {
		t.Errorf("Hash after a change to unread files = %s, want %s", after, before)
	}
}

// An image's hash changes with its Dockerfile.
func TestAnImageHashChangesWithItsDockerfile(t *testing.T) {
	root := aModule(t)
	before := hashOf(t, root, "tool", arch)

	change(t, root, "images/tool/Dockerfile")
	after := hashOf(t, root, "tool", arch)

	// Report a hash that stays the same
	if after == before {
		t.Errorf("Hash after a change to the Dockerfile = %s, want a new hash", after)
	}
}

// An image's hash changes with the script that builds every image from its Dockerfile.
func TestAnImageHashChangesWithTheScriptThatBuildsIt(t *testing.T) {
	root := aModule(t)
	before := hashOf(t, root, "plain", arch)

	change(t, root, "images/build.sh")
	after := hashOf(t, root, "plain", arch)

	// Report a hash that stays the same
	if after == before {
		t.Errorf("Hash after a change to the build script = %s, want a new hash", after)
	}
}

// An image whose Dockerfile builds no Go command hashes every file it copies.
func TestAnImageWithoutGoHashesEveryFileItCopies(t *testing.T) {
	root := aModule(t)
	before := hashOf(t, root, "plain", arch)

	change(t, root, "images/plain/script.sh")
	after := hashOf(t, root, "plain", arch)

	// Report a hash that stays the same
	if after == before {
		t.Errorf("Hash after a change to a copied file = %s, want a new hash", after)
	}
}

// An image's hash changes with a copied file's executable bit, which the image keeps.
func TestAnImageHashChangesWithAFilesExecutableBit(t *testing.T) {
	root := aModule(t)
	before := hashOf(t, root, "plain", arch)

	// Stop when the mode stays unchanged
	if err := os.Chmod(filepath.Join(root, "images/plain/script.sh"), 0o700); err != nil { //nolint:gosec // the image keeps the script executable
		t.Fatalf("Setup: chmod = %v", err)
	}
	after := hashOf(t, root, "plain", arch)

	// Report a hash that stays the same
	if after == before {
		t.Errorf("Hash after a change to the executable bit = %s, want a new hash", after)
	}
}

// An image's hash differs between the architectures it builds for.
func TestAnImageHashDiffersPerArchitecture(t *testing.T) {
	root := aModule(t)

	amd64 := hashOf(t, root, "plain", "amd64")
	arm64 := hashOf(t, root, "plain", "arm64")

	// Report one hash for both architectures
	if amd64 == arm64 {
		t.Errorf("Hash for amd64 and arm64 = %s, want one hash each", amd64)
	}
}

// An image's reference names its architecture and hash in the store, the tag every run pulls it by.
func TestAnImageRefNamesItsArchitectureAndHashInTheStore(t *testing.T) {
	root := aModule(t)
	sum := hashOf(t, root, "tool", arch)

	ref, err := Ref(root, "tool", arch)

	// Report a reference other than the store's tag for the hash
	if want := Store + ":tool-" + arch + "-" + sum; err != nil || ref != want {
		t.Errorf("Ref(tool, %s) = %q, %v, want %q", arch, ref, err, want)
	}
}

// The VM's hash changes with an image the VM holds.
func TestTheVMHashChangesWithAnImageItHolds(t *testing.T) {
	root := aModule(t)
	before := hashOf(t, root, aVM.name, arch)

	change(t, root, "images/plain/script.sh")
	after := hashOf(t, root, aVM.name, arch)

	// Report a hash that stays the same
	if after == before {
		t.Errorf("VM hash after a change to an image it holds = %s, want a new hash", after)
	}
}

// The VM's hash changes with a file its build copies.
func TestTheVMHashChangesWithAFileItsBuildCopies(t *testing.T) {
	root := aModule(t)
	before := hashOf(t, root, aVM.name, arch)

	change(t, root, "vm/rootfs/etc/example")
	after := hashOf(t, root, aVM.name, arch)

	// Report a hash that stays the same
	if after == before {
		t.Errorf("VM hash after a change to a copied file = %s, want a new hash", after)
	}
}

// The VM's hash changes with a source file of the command it holds.
func TestTheVMHashChangesWithItsCommandsSource(t *testing.T) {
	root := aModule(t)
	before := hashOf(t, root, aVM.name, arch)

	change(t, root, "cmd/tool/main.go")
	after := hashOf(t, root, aVM.name, arch)

	// Report a hash that stays the same
	if after == before {
		t.Errorf("VM hash after a change to its command = %s, want a new hash", after)
	}
}

// buildScript is the script that builds the VM image from the repository's files.
const buildScript = "vm/build.sh"

// copied matches each path the VM's build script names below its own folder.
var copied = regexp.MustCompile(`\$\{here\}/([^"\s]*)`)

// The VM's hash covers every file of the repository its build script copies or sources.
func TestTheVMHashCoversEveryFileItsBuildReads(t *testing.T) {
	data, err := os.ReadFile(buildScript)
	// Stop when the build script stays unread
	if err != nil {
		t.Fatalf("Setup: read %s = %v", buildScript, err)
	}

	var missing []string
	// Hold each path the script names to the VM's inputs
	for _, m := range copied.FindAllStringSubmatch(string(data), -1) {
		path := filepath.ToSlash(filepath.Join("images/vm", m[1]))
		// Name the path the VM's hash leaves out
		if !covered(path, vm.files) {
			missing = append(missing, path)
		}
	}

	// Require every path the build reads in the hash
	if len(missing) > 0 {
		t.Errorf("the VM's hash leaves out %v, which %s reads", missing, buildScript)
	}
}

// Every image under images/ hashes for every architecture it ships for.
func TestEveryImageHashes(t *testing.T) {
	names := append(stackImages(t), vm.name)

	// Hash each image for each architecture
	for _, name := range names {
		// Hash the image for one architecture
		for _, a := range []string{"amd64", "arm64"} {
			sum, err := Hash("..", name, a)

			// Report an image that fails to hash
			if err != nil || len(sum) != 64 {
				t.Errorf("Hash(%s, %s) = %q, %v, want a sha256 in hex", name, a, sum, err)
			}
		}
	}
}

// stackImages hands back the name of every image under images/ that a Dockerfile builds.
func stackImages(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("*/Dockerfile")
	// Stop when the Dockerfiles stay unlisted
	if err != nil || len(files) == 0 {
		t.Fatalf("Setup: list the Dockerfiles = %v, %v", files, err)
	}
	var names []string
	// Name each image by its folder
	for _, file := range files {
		names = append(names, filepath.Dir(file))
	}
	return names
}

// covered reports whether a pattern names the path itself or a directory above it.
func covered(path string, patterns []string) bool {
	// Match each pattern as the path itself or a directory tree holding it
	for _, pattern := range patterns {
		// Accept the path itself or a path inside the directory
		if path == pattern || strings.HasPrefix(path, pattern+"/") {
			return true
		}
	}
	return false
}

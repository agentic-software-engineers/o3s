// Package images names what goes into each image the workflows build, so a build runs once per content hash and
// every later run with the same inputs takes the image it made.
//
// An image a Dockerfile builds takes its Dockerfile, and either the source files its Go commands' builds read with
// the module's go.mod and go.sum, or, where it builds no Go, every file it copies. The VM image takes the files its
// build copies, the source files of the command it carries and the hashes of the images it holds. Every hash names
// the image and its architecture, as each architecture is a build of its own.
package images

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// machine is a VM image a build makes from files of the repository, the build of one command and the images it holds.
type machine struct {
	name    string
	files   []string
	command string
	images  []string
}

// vm is the base image a home's VM boots from, as images/vm/build.sh makes it with the release files and the stack's
// images.
var vm = machine{
	name: "vm",
	files: []string{
		"images/vm/build.sh",
		"images/vm/fetch.sh",
		"images/vm/o3s-seal.service",
		"images/vm/provision.sh",
		"images/vm/rootfs",
		"images/vm/seal.sh",
		"install.sh",
		"internal/home/stack/trust.env",
		"internal/vm/rootfs",
		"internal/vm/versions.env",
	},
	command: "./cmd/o3s",
	images:  []string{"bridge", "cage", "nri"},
}

// Hash hands back the content hash of the named image for the architecture, read from the repository at root: the VM
// image by its name, and every other image by its Dockerfile under images/.
func Hash(root, name, arch string) (string, error) {
	// Hash the VM image from its build's inputs
	if name == vm.name {
		return vm.hash(root, arch)
	}
	return hashImage(root, name, arch)
}

// hashImage hands back the content hash of the image images/<name>/Dockerfile builds for the architecture.
func hashImage(root, name, arch string) (string, error) {
	dockerfile := path.Join("images", name, "Dockerfile")
	data, err := os.ReadFile(filepath.Join(root, dockerfile))
	// Hand back a Dockerfile that stays unread
	if err != nil {
		return "", err
	}
	df := ReadDockerfile(string(data))
	files := []string{dockerfile}
	// Take the Go build's sources where the image builds Go, and every copied file otherwise
	if len(df.Commands) > 0 {
		sources, err := goSources(root, arch, df.Commands...)
		// Hand back a build that stays unlisted
		if err != nil {
			return "", err
		}
		files = append(files, sources...)
	} else {
		files = append(files, df.Copies...)
	}
	return digest(root, name, arch, files, nil)
}

// hash hands back the content hash of the VM image for the architecture.
func (m machine) hash(root, arch string) (string, error) {
	sources, err := goSources(root, arch, m.command)
	// Hand back a build that stays unlisted
	if err != nil {
		return "", err
	}
	var held []string
	// Take the hash of every image the VM holds
	for _, name := range m.images {
		sum, err := hashImage(root, name, arch)
		// Hand back an image that fails to hash
		if err != nil {
			return "", err
		}
		held = append(held, name+" "+sum)
	}
	return digest(root, m.name, arch, append(slices.Clone(m.files), sources...), held)
}

// Dockerfile is what one Dockerfile builds from its context: the Go packages its builds name and the sources it
// copies from the context.
type Dockerfile struct {
	Commands []string
	Copies   []string
}

// ReadDockerfile reads the Go packages each RUN line builds and the sources each COPY line takes from the context.
func ReadDockerfile(data string) Dockerfile {
	var df Dockerfile
	// Read each instruction with its continued lines joined
	for line := range strings.Lines(strings.ReplaceAll(data, "\\\n", " ")) {
		fields := strings.Fields(line)
		// Leave out an empty line
		if len(fields) == 0 {
			continue
		}
		// Take the command packages of a Go build a RUN line starts
		if fields[0] == "RUN" {
			df.Commands = append(df.Commands, builtPackages(fields[1:])...)
		}
		// Take the sources of a copy from the build context, the last field its target
		if fields[0] == "COPY" {
			df.Copies = append(df.Copies, contextSources(fields[1:])...)
		}
	}
	return df
}

// contextSources hands back the sources a COPY line's arguments take from the build context, none where it copies
// from a stage or an image.
func contextSources(args []string) []string {
	var sources []string
	// Read the flags ahead of the sources
	for i, arg := range args {
		// Leave a copy from a stage or an image to that stage or image
		if strings.HasPrefix(arg, "--from=") {
			return nil
		}
		// Take the words after the flags, the last one the target
		if !strings.HasPrefix(arg, "--") {
			sources = args[i : len(args)-1]
			break
		}
	}
	return sources
}

// valued names the build flags that take their value as the next word.
var valued = map[string]bool{
	"-asmflags": true, "-buildmode": true, "-gcflags": true, "-ldflags": true, "-mod": true,
	"-o": true, "-overlay": true, "-p": true, "-pgo": true, "-tags": true, "-toolexec": true,
}

// builtPackages hands back the packages each go build in a shell command names, its flags and their values left out.
func builtPackages(words []string) []string {
	var packages []string
	// Find each go build and read the arguments up to the end of its command
	for i := 0; i+1 < len(words); i++ {
		// Skip every word that starts no go build
		if words[i] != "go" || words[i+1] != "build" {
			continue
		}
		// Read the arguments that follow, a flag's value with it
		for j := i + 2; j < len(words); j++ {
			word := words[j]
			// Close the build's arguments at the shell's next command
			if word == "&&" || word == "||" || word == ";" || word == "|" {
				break
			}
			// Step over a flag, and over the next word where the flag takes it as its value
			if strings.HasPrefix(word, "-") {
				name, _, inline := strings.Cut(word, "=")
				// Step over the value the flag takes as the next word
				if valued[name] && !inline {
					j++
				}
				continue
			}
			pkg, closed := strings.CutSuffix(word, ";")
			packages = append(packages, pkg)
			// Close the build's arguments at the word a semicolon ends
			if closed {
				break
			}
		}
	}
	return packages
}

// listed is the part of a package go list prints that names the files a build of it reads.
type listed struct {
	Dir        string
	Module     *struct{ Main bool }
	GoFiles    []string
	SFiles     []string
	HFiles     []string
	SysoFiles  []string
	EmbedFiles []string
}

// goSources hands back the module's files a static Linux build of the commands for the architecture reads, with the
// module's go.mod and go.sum, relative to the root.
func goSources(root, arch string, commands ...string) ([]string, error) {
	top, err := filepath.Abs(root)
	// Hand back a root that stays unresolved
	if err != nil {
		return nil, err
	}
	fields := "-json=Dir,Module,GoFiles,SFiles,HFiles,SysoFiles,EmbedFiles"
	list := exec.Command("go", append([]string{"list", "-deps", fields}, commands...)...) //nolint:gosec,noctx // go list reads the packages a Dockerfile names and ends once it lists them
	list.Dir = root
	list.Env = append(os.Environ(), "GOOS=linux", "GOARCH="+arch, "CGO_ENABLED=0")
	list.Stderr = os.Stderr
	out, err := list.Output()
	// Hand back a build that stays unlisted
	if err != nil {
		return nil, fmt.Errorf("GOARCH=%s go list -deps %v: %w", arch, commands, err)
	}
	files := []string{"go.mod", "go.sum"}
	dec := json.NewDecoder(strings.NewReader(string(out)))
	// Read each package the build takes
	for {
		var pkg listed
		err := dec.Decode(&pkg)
		// End at the last package
		if errors.Is(err, io.EOF) {
			break
		}
		// Hand back a listing that fails to decode
		if err != nil {
			return nil, err
		}
		// Leave out the packages of other modules, which go.sum pins
		if pkg.Module == nil || !pkg.Module.Main {
			continue
		}
		// Name each file the package's build reads relative to the root
		for _, name := range slices.Concat(pkg.GoFiles, pkg.SFiles, pkg.HFiles, pkg.SysoFiles, pkg.EmbedFiles) {
			rel, err := filepath.Rel(top, filepath.Join(pkg.Dir, name))
			// Hand back a file outside the root
			if err != nil {
				return nil, err
			}
			files = append(files, filepath.ToSlash(rel))
		}
	}
	return files, nil
}

// digest hashes the image's name and architecture, every file under the paths with its executable bit and the lines
// given, in an order that holds across runs.
func digest(root, name, arch string, paths, lines []string) (string, error) {
	var entries []string
	// Take each file under every path
	for _, p := range paths {
		err := filepath.WalkDir(filepath.Join(root, p), func(file string, d fs.DirEntry, err error) error {
			// Hand back a path that fails to read
			if err != nil {
				return err
			}
			// Step into a folder for the files it holds
			if d.IsDir() {
				return nil
			}
			entry, err := fileEntry(root, file, d)
			// Hand back a file that fails to hash
			if err != nil {
				return err
			}
			entries = append(entries, entry)
			return nil
		})
		// Hand back a path that fails to walk
		if err != nil {
			return "", err
		}
	}
	slices.Sort(entries)
	entries = slices.Compact(entries)
	sum := sha256.New()
	fmt.Fprintf(sum, "%s %s\n", name, arch)
	// Write each file's entry, then each line given
	for _, line := range slices.Concat(entries, lines) {
		fmt.Fprintln(sum, line)
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

// fileEntry names one file by its path relative to the root, its kind and its content's hash: a link by its target,
// and a regular file with its executable bit.
func fileEntry(root, file string, d fs.DirEntry) (string, error) {
	rel, err := filepath.Rel(root, file)
	// Hand back a file outside the root
	if err != nil {
		return "", err
	}
	rel = filepath.ToSlash(rel)
	// Name a link by its target
	if d.Type()&fs.ModeSymlink != 0 {
		target, err := os.Readlink(file)
		return "link " + rel + " " + target, err
	}
	info, err := d.Info()
	// Hand back a file whose mode stays unread
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(file)
	// Hand back a file that stays unread
	if err != nil {
		return "", err
	}
	kind := "file"
	// Mark a file the image keeps executable
	if info.Mode()&0o100 != 0 {
		kind = "exec"
	}
	return fmt.Sprintf("%s %s %x", kind, rel, sha256.Sum256(data)), nil
}

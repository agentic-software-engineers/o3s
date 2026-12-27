package images_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// root is the repository's root, the context every image builds from.
const root = ".."

// workflow is the workflow that builds and boots the images on a pull request and on main when a change touches what
// they hold.
const workflow = "../.github/workflows/vm-image.yaml"

// image is one Dockerfile that builds Go commands, with what its build stage copies.
type image struct {
	dir      string
	commands []string
	copies   []string
}

// goImages hands back every image under images/ whose Dockerfile builds a Go command.
func goImages(t *testing.T) []image {
	t.Helper()
	files, err := filepath.Glob("*/Dockerfile")
	// Stop when the images stay unlisted
	if err != nil || len(files) == 0 {
		t.Fatalf("Setup: list the Dockerfiles = %v, %v", files, err)
	}
	var images []image
	// Read every Dockerfile for its commands and its copies
	for _, file := range files {
		data, err := os.ReadFile(file)
		// Stop when a Dockerfile stays unread
		if err != nil {
			t.Fatalf("Setup: read %s = %v", file, err)
		}
		img := image{dir: "images/" + filepath.Dir(file)}
		// Take the packages each build line names and the sources each copy from the context names
		for line := range strings.Lines(strings.ReplaceAll(string(data), "\\\n", " ")) {
			fields := strings.Fields(line)
			// Take the command packages of a Go build a RUN line starts
			if len(fields) > 0 && fields[0] == "RUN" {
				img.commands = append(img.commands, builtPackages(fields[1:])...)
			}
			// Take the sources of a copy from the build context, the last field its target
			if len(fields) > 2 && fields[0] == "COPY" && !strings.HasPrefix(fields[1], "--") {
				img.copies = append(img.copies, fields[1:len(fields)-1]...)
			}
		}
		// Keep the images that build Go
		if len(img.commands) > 0 {
			images = append(images, img)
		}
	}
	// Require a Dockerfile that builds Go, so the checks always hold an image
	if len(images) == 0 {
		t.Fatalf("Setup: no Dockerfile in %v runs go build", files)
	}
	return images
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

// arches are the architectures the images ship for, each a build of its own.
var arches = []string{"amd64", "arm64"}

// format prints the directory of each package the module itself holds.
const format = "{{if and .Module .Module.Main}}{{.Dir}}{{end}}"

// sources hands back the module's files and directories a build of the commands reads, relative to the root.
func sources(t *testing.T, commands []string) []string {
	t.Helper()
	top, err := filepath.Abs(root)
	// Stop when the root stays unresolved
	if err != nil {
		t.Fatalf("Setup: resolve the root = %v", err)
	}
	found := []string{"go.mod", "go.sum"}
	// List the packages each command's build reads on every architecture the images ship for
	for _, arch := range arches {
		// List the packages one command's build reads
		for _, command := range commands {
			list := exec.CommandContext(t.Context(), "go", "list", "-deps", "-f", format, command)
			list.Dir = root
			list.Env = append(os.Environ(), "GOOS=linux", "GOARCH="+arch, "CGO_ENABLED=0")
			out, err := list.Output()
			// Stop when the build stays unlisted
			if err != nil {
				t.Fatalf("Setup: GOARCH=%s go list -deps %s = %v", arch, command, err)
			}
			// Name every package directory relative to the root
			for dir := range strings.FieldsSeq(string(out)) {
				rel, err := filepath.Rel(top, dir)
				// Stop when a package lies outside the root
				if err != nil {
					t.Fatalf("Setup: place %s under the root = %v", dir, err)
				}
				found = append(found, filepath.ToSlash(rel))
			}
		}
	}
	slices.Sort(found)
	return slices.Compact(found)
}

// trigger is one event that starts the workflow, with the paths a change must touch to start it.
type trigger struct {
	Paths []string `yaml:"paths"`
}

// pathsFilter hands back the paths whose changes start the workflow on the event, as YAML reads them with every alias
// resolved.
func pathsFilter(t *testing.T, event string) []string {
	t.Helper()
	data, err := os.ReadFile(workflow)
	// Stop when the workflow stays unread
	if err != nil {
		t.Fatalf("Setup: read %s = %v", workflow, err)
	}
	var doc struct {
		On map[string]yaml.Node `yaml:"on"`
	}
	// Stop when the workflow holds no YAML
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("Setup: decode %s = %v", workflow, err)
	}
	node := doc.On[event]
	var on trigger
	// Stop when the event's settings hold no trigger
	if err := node.Decode(&on); err != nil {
		t.Fatalf("Setup: decode %s's %s trigger = %v", workflow, event, err)
	}
	paths := on.Paths
	// Stop when the event names no paths filter
	if len(paths) == 0 {
		t.Fatalf("Setup: %s holds no %s paths filter", workflow, event)
	}
	return paths
}

// covered reports whether a pattern names the path itself or a directory above it.
func covered(path string, patterns []string) bool {
	// Match each pattern as the path itself or a directory tree holding it
	for _, pattern := range patterns {
		dir := strings.TrimSuffix(strings.TrimSuffix(pattern, "/**"), "/")
		// Accept the path itself or a path inside the directory
		if path == dir || strings.HasPrefix(path, dir+"/") {
			return true
		}
	}
	return false
}

// Every image copies each package its commands import, so the build finds every import in its context.
func TestImagesCopyEveryPackageTheirCommandsImport(t *testing.T) {
	images := goImages(t)

	var missing []string
	// Hold each image's copies to the sources its commands read
	for _, img := range images {
		// Flag each source no copy carries into the build
		for _, src := range sources(t, img.commands) {
			// Name the source the image leaves out
			if !covered(src, img.copies) {
				missing = append(missing, img.dir+": "+src)
			}
		}
	}

	// Require every source copied
	if len(missing) > 0 {
		t.Errorf("Dockerfiles copy no %v, want a COPY line for each", missing)
	}
}

// The VM image workflow runs on every change to the images it builds or to a package their commands import, on a pull
// request and on main.
func TestTheVMImageWorkflowRunsOnEverySourceOfItsImages(t *testing.T) {
	images := goImages(t)

	// Hold the filter of each event that starts the workflow
	for _, event := range []string{"pull_request", "push"} {
		paths := pathsFilter(t, event)
		var missing []string
		// Hold the filter to each image's definition and the sources its commands read
		for _, img := range images {
			// Flag each source the filter leaves out
			for _, src := range append([]string{img.dir}, sources(t, img.commands)...) {
				// Name the source a change to which starts no run
				if !covered(src, paths) {
					missing = append(missing, src)
				}
			}
		}

		// Require every source in the filter, each named once
		if len(missing) > 0 {
			slices.Sort(missing)
			t.Errorf("%s %s paths filter misses %v, want an entry for each", workflow, event, slices.Compact(missing))
		}
	}
}

// A build's arguments end with the word a semicolon closes, so the next command's words stay out of its packages.
func TestABuildEndsAtTheSemicolonThatClosesItsLastWord(t *testing.T) {
	words := strings.Fields("go build -o /out/a ./cmd/a; echo ./cmd/b")

	packages := builtPackages(words)

	// Require the one package the build names
	if !slices.Equal(packages, []string{"./cmd/a"}) {
		t.Errorf("builtPackages(%q) = %q, want [./cmd/a]", words, packages)
	}
}

// fetcher is the script that holds the one function every download in the images' scripts runs through.
const fetcher = "vm/fetch.sh"

// Every download in the images' scripts runs through the one function that retries a transient failure.
func TestEveryDownloadRetriesATransientFailure(t *testing.T) {
	scripts, err := filepath.Glob("*/*.sh")
	// Stop when the scripts stay unlisted
	if err != nil || len(scripts) == 0 {
		t.Fatalf("Setup: list the scripts = %v, %v", scripts, err)
	}
	fetch, err := os.ReadFile(fetcher)
	// Stop when the fetching script stays unread
	if err != nil {
		t.Fatalf("Setup: read %s = %v", fetcher, err)
	}

	var direct []string
	// Read each script other than the fetching one for a curl call of its own
	for _, script := range scripts {
		// Leave the fetching script, which holds the one curl call
		if script == fetcher {
			continue
		}
		data, err := os.ReadFile(script)
		// Stop when a script stays unread
		if err != nil {
			t.Fatalf("Setup: read %s = %v", script, err)
		}
		// Name each command line that runs curl itself, comments left out
		for n, line := range strings.Split(string(data), "\n") {
			// Flag a command line whose words hold curl
			if !strings.HasPrefix(strings.TrimSpace(line), "#") && slices.Contains(strings.Fields(line), "curl") {
				direct = append(direct, script+":"+strconv.Itoa(n+1))
			}
		}
	}

	// Require every download to run through the fetching function
	if len(direct) > 0 {
		t.Errorf("curl runs directly at %v, want each download through fetch in %s", direct, fetcher)
	}
	// Require the fetching function to retry a transient failure
	if !strings.Contains(string(fetch), "--retry ") {
		t.Errorf("%s runs curl without --retry, want it to retry a transient failure", fetcher)
	}
}

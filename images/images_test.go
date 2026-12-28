package images_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/agentic-software-engineers/o3s/images"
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
	var found []image
	// Read every Dockerfile for its commands and its copies
	for _, file := range files {
		data, err := os.ReadFile(file)
		// Stop when a Dockerfile stays unread
		if err != nil {
			t.Fatalf("Setup: read %s = %v", file, err)
		}
		df := images.ReadDockerfile(string(data))
		img := image{dir: "images/" + filepath.Dir(file), commands: df.Commands, copies: df.Copies}
		// Keep the images that build Go
		if len(img.commands) > 0 {
			found = append(found, img)
		}
	}
	// Require a Dockerfile that builds Go, so the checks always hold an image
	if len(found) == 0 {
		t.Fatalf("Setup: no Dockerfile in %v runs go build", files)
	}
	return found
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

// The VM image workflow runs on every change to a file the VM's hash reads, on a pull request and on main.
func TestTheVMImageWorkflowRunsOnEveryInputOfTheVM(t *testing.T) {
	var inputs []string
	// Take the VM's inputs on every architecture it ships for
	for _, arch := range arches {
		files, err := images.Inputs(root, "vm", arch)
		// Stop when the VM's inputs stay unlisted
		if err != nil {
			t.Fatalf("Setup: Inputs(vm, %s) = %v", arch, err)
		}
		inputs = append(inputs, files...)
	}

	// Hold the filter of each event that starts the workflow
	for _, event := range []string{"pull_request", "push"} {
		paths := pathsFilter(t, event)
		var missing []string
		// Flag each input the filter leaves out
		for _, file := range inputs {
			// Name the input a change to which starts no run
			if !covered(file, paths) {
				missing = append(missing, file)
			}
		}

		// Require every input in the filter, each named once
		if len(missing) > 0 {
			slices.Sort(missing)
			t.Errorf("%s %s paths filter misses %v, want an entry for each", workflow, event, slices.Compact(missing))
		}
	}
}

// script matches each script under images/ a build step runs.
var script = regexp.MustCompile(`images/[\w/.-]+\.sh`)

// runScripts hands back every script under images/ the run steps of the named job of a workflow or action file run.
func runScripts(t *testing.T, file, job string) []string {
	t.Helper()
	data, err := os.ReadFile(file)
	// Stop when the file stays unread
	if err != nil {
		t.Fatalf("Setup: read %s = %v", file, err)
	}
	type steps struct {
		Steps []struct {
			Run string `yaml:"run"`
		} `yaml:"steps"`
	}
	var doc struct {
		Jobs map[string]steps `yaml:"jobs"`
		Runs steps            `yaml:"runs"`
	}
	// Stop when the file holds no YAML
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("Setup: decode %s = %v", file, err)
	}
	found := doc.Runs
	// Read the named job's steps, where the file is a workflow
	if job != "" {
		found = doc.Jobs[job]
	}
	var scripts []string
	// Take every script each step runs
	for _, step := range found.Steps {
		scripts = append(scripts, script.FindAllString(step.Run, -1)...)
	}
	// Require a script, so the check always holds one
	if len(scripts) == 0 {
		t.Fatalf("Setup: %s runs no script under images/", file)
	}
	return scripts
}

// Every image's hash covers each script its build runs, so a change to how an image builds makes a new hash.
func TestEveryImageHashCoversTheScriptsItsBuildRuns(t *testing.T) {
	builds := []struct{ image, file, job string }{
		{"bridge", "../.github/actions/stack-images/action.yaml", ""},
		{"cage", "../.github/actions/stack-images/action.yaml", ""},
		{"nri", "../.github/actions/stack-images/action.yaml", ""},
		{"vm", "../.github/workflows/vm-image-build.yaml", "image"},
	}

	// Hold each image's inputs to the scripts its build runs
	for _, build := range builds {
		inputs, err := images.Inputs(root, build.image, "amd64")
		// Stop when the image's inputs stay unlisted
		if err != nil {
			t.Fatalf("Setup: Inputs(%s) = %v", build.image, err)
		}
		// Flag each script the hash leaves out
		for _, s := range runScripts(t, build.file, build.job) {
			// Report the script the image's hash misses
			if !slices.Contains(inputs, s) {
				t.Errorf("the %s image's hash leaves out %s, which %s runs", build.image, s, build.file)
			}
		}
	}
}

// Every workflow and action takes an image's reference from the hash command, so the reference has one owner.
func TestEveryWorkflowTakesImageRefsFromTheHashCommand(t *testing.T) {
	workflows, errWorkflows := filepath.Glob("../.github/workflows/*.yaml")
	actions, errActions := filepath.Glob("../.github/actions/*/action.yaml")
	// Stop when the files stay unlisted
	if errWorkflows != nil || errActions != nil || len(workflows) == 0 || len(actions) == 0 {
		t.Fatalf("Setup: list the workflows and actions = %v, %v, %v, %v", workflows, errWorkflows, actions, errActions)
	}

	// Read each file for a reference of its own
	for _, file := range append(workflows, actions...) {
		data, err := os.ReadFile(file)
		// Stop when a file stays unread
		if err != nil {
			t.Fatalf("Setup: read %s = %v", file, err)
		}
		// Report a file that spells the store itself
		if strings.Contains(string(data), images.Store) {
			t.Errorf("%s names %s, want its references from go run ./images/hash -ref", file, images.Store)
		}
	}
}

// loop matches the images a run step takes one by one.
var loop = regexp.MustCompile(`for name in ([\w ]+); do`)

// loopedImages hands back the images the run steps of the named job of a workflow or action file take one by one.
func loopedImages(t *testing.T, file, job string) []string {
	t.Helper()
	data, err := os.ReadFile(file)
	// Stop when the file stays unread
	if err != nil {
		t.Fatalf("Setup: read %s = %v", file, err)
	}
	type steps struct {
		Steps []struct {
			Run string `yaml:"run"`
		} `yaml:"steps"`
	}
	var doc struct {
		Jobs map[string]steps `yaml:"jobs"`
		Runs steps            `yaml:"runs"`
	}
	// Stop when the file holds no YAML
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("Setup: decode %s = %v", file, err)
	}
	found := doc.Runs
	// Read the named job's steps, where the file is a workflow
	if job != "" {
		found = doc.Jobs[job]
	}
	// Take the images of the first step that loops over them
	for _, step := range found.Steps {
		// Read the images the step names
		if m := loop.FindStringSubmatch(step.Run); m != nil {
			return strings.Fields(m[1])
		}
	}
	t.Fatalf("Setup: %s takes no images one by one", file)
	return nil
}

// The ready job looks up every image the stack's action loads, so a run it finds cached holds no image to build.
func TestTheCacheCheckLooksUpEveryImageTheStackLoads(t *testing.T) {
	files, err := filepath.Glob("*/Dockerfile")
	// Stop when the Dockerfiles stay unlisted
	if err != nil || len(files) == 0 {
		t.Fatalf("Setup: list the Dockerfiles = %v, %v", files, err)
	}
	var want []string
	// Name each image by its folder
	for _, file := range files {
		want = append(want, filepath.Dir(file))
	}

	loaded := loopedImages(t, "../.github/actions/stack-images/action.yaml", "")
	checked := loopedImages(t, "../.github/workflows/test.yaml", "ready")

	// Report a list other than every image a Dockerfile builds
	if !slices.Equal(loaded, want) || !slices.Equal(checked, want) {
		t.Errorf("the stack loads %v and the ready job looks up %v, want %v each", loaded, checked, want)
	}
}

// A build's arguments end with the word a semicolon closes, so the next command's words stay out of its packages.
func TestABuildEndsAtTheSemicolonThatClosesItsLastWord(t *testing.T) {
	dockerfile := "RUN go build -o /out/a ./cmd/a; echo ./cmd/b\n"

	packages := images.ReadDockerfile(dockerfile).Commands

	// Require the one package the build names
	if !slices.Equal(packages, []string{"./cmd/a"}) {
		t.Errorf("ReadDockerfile(%q).Commands = %q, want [./cmd/a]", dockerfile, packages)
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

package images_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// root is the repository's root, the context every image builds from.
const root = ".."

// workflow is the workflow that builds and boots the images on a pull request that changes what they hold.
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
		for line := range strings.Lines(string(data)) {
			fields := strings.Fields(line)
			// Take the command package of a Go build
			if strings.Contains(line, "go build ") {
				img.commands = append(img.commands, fields[len(fields)-1])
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
	return images
}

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
	// List the packages each command's build for the image's platform reads
	for _, command := range commands {
		list := exec.CommandContext(t.Context(), "go", "list", "-deps", "-f", format, command)
		list.Dir = root
		list.Env = append(os.Environ(), "GOOS=linux", "CGO_ENABLED=0")
		out, err := list.Output()
		// Stop when the build stays unlisted
		if err != nil {
			t.Fatalf("Setup: go list -deps %s = %v", command, err)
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
	return found
}

// pathsFilter hands back the paths whose changes start the workflow on a pull request.
func pathsFilter(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(workflow)
	// Stop when the workflow stays unread
	if err != nil {
		t.Fatalf("Setup: read %s = %v", workflow, err)
	}
	_, rest, _ := strings.Cut(string(data), "\n  pull_request:\n")
	_, rest, found := strings.Cut(rest, "    paths:\n")
	// Stop when the workflow names no paths filter
	if !found {
		t.Fatalf("Setup: %s holds no pull_request paths filter", workflow)
	}
	var paths []string
	// Take each entry of the list, which ends at the first line of another key
	for line := range strings.Lines(rest) {
		entry, ok := strings.CutPrefix(strings.TrimSpace(line), "- ")
		// Close the list at the first line that is no entry
		if !ok {
			break
		}
		paths = append(paths, strings.Trim(entry, `'"`))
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

// The VM image workflow runs on every change to the images it builds or to a package their commands import.
func TestTheVMImageWorkflowRunsOnEverySourceOfItsImages(t *testing.T) {
	images := goImages(t)
	paths := pathsFilter(t)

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
		t.Errorf("%s paths filter misses %v, want an entry for each", workflow, slices.Compact(missing))
	}
}

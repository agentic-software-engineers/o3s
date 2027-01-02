// Package suites_test checks the paths a change can touch and still leave the long suites out.
package suites_test

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

// root is the repository's root, where the module and the workflow live.
const root = "../.."

// workflow is the workflow whose ready job names the paths a change can touch and still leave the long suites out.
const workflow = root + "/.github/workflows/test.yaml"

// systems are the systems o3s builds for, each with files of its own.
var systems = []string{"darwin", "linux", "windows"}

// named hands back the patterns of paths the state step of the ready job holds in the given variable.
func named(t *testing.T, name string) []string {
	t.Helper()
	data, err := os.ReadFile(workflow)
	// Stop when the workflow stays unread
	if err != nil {
		t.Fatalf("Setup: read %s = %v", workflow, err)
	}
	var doc struct {
		Jobs map[string]struct {
			Steps []struct {
				ID  string            `yaml:"id"`
				Env map[string]string `yaml:"env"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	// Stop when the workflow holds no YAML
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("Setup: decode %s = %v", workflow, err)
	}
	var patterns []string
	// Take the patterns of the step that names the ready job's state
	for _, step := range doc.Jobs["ready"].Steps {
		// Read the state step alone
		if step.ID != "state" {
			continue
		}
		patterns = append(patterns, strings.Fields(step.Env[name])...)
	}
	// Stop when the step names no pattern
	if len(patterns) == 0 {
		t.Fatalf("Setup: %s's ready job names no patterns in %s in its state step", workflow, name)
	}
	return patterns
}

// matches reports whether a pattern matches the path the way the shell's [[ == ]] does, with * matching any run of
// characters, slashes among them.
func matches(pattern, path string) bool {
	expr := "^" + strings.ReplaceAll(regexp.QuoteMeta(pattern), `\*`, ".*") + "$"
	return regexp.MustCompile(expr).MatchString(path)
}

// pkg is the part of go list's output that names the files a build and a test of one package read.
type pkg struct {
	Dir             string
	Module          *struct{ Main bool }
	GoFiles         []string
	CgoFiles        []string
	EmbedFiles      []string
	TestGoFiles     []string
	TestEmbedFiles  []string
	XTestGoFiles    []string
	XTestEmbedFiles []string
}

// read hands back every file of the module that a build or a test reads on any system o3s builds for, relative to the
// root, with every suite's build tag set.
func read(t *testing.T) []string {
	t.Helper()
	top, err := filepath.Abs(root)
	// Stop when the root stays unresolved
	if err != nil {
		t.Fatalf("Setup: resolve the root = %v", err)
	}
	var files []string
	// List the packages on every system o3s builds for
	for _, system := range systems {
		list := exec.CommandContext(t.Context(), "go", "list", "-e", "-deps", "-test", "-tags", "e2e,integration", "-json", "./...")
		list.Dir = root
		list.Env = append(os.Environ(), "GOOS="+system)
		out, err := list.Output()
		// Stop when the packages stay unlisted
		if err != nil {
			t.Fatalf("Setup: GOOS=%s go list = %v", system, err)
		}
		decoder := json.NewDecoder(strings.NewReader(string(out)))
		// Read every package go list names
		for {
			var p pkg
			err := decoder.Decode(&p)
			// End at the last package
			if errors.Is(err, io.EOF) {
				break
			}
			// Stop when a package stays undecoded
			if err != nil {
				t.Fatalf("Setup: decode GOOS=%s go list = %v", system, err)
			}
			// Leave out the packages of other modules
			if p.Module == nil || !p.Module.Main {
				continue
			}
			// Name each file the package reads relative to the root
			for _, group := range [][]string{p.GoFiles, p.CgoFiles, p.EmbedFiles, p.TestGoFiles, p.TestEmbedFiles, p.XTestGoFiles, p.XTestEmbedFiles} {
				// Place each file of the group under the root
				for _, file := range group {
					rel, err := filepath.Rel(top, filepath.Join(p.Dir, file))
					// Stop when a file lies outside the root
					if err != nil {
						t.Fatalf("Setup: place %s under the root = %v", file, err)
					}
					files = append(files, filepath.ToSlash(rel))
				}
			}
		}
	}
	return files
}

// The paths a pull request can touch and still leave the long suites out hold no file a build or a test reads, so a
// change the suites skip leaves the binary they run the way it was.
func TestTheSuitesSkipOnlyPathsNoBuildReads(t *testing.T) {
	patterns := named(t, "ASIDE")

	var found []string
	// Name each file a build reads that a pattern sets aside
	for _, file := range read(t) {
		// Match the file against every pattern
		for _, pattern := range patterns {
			// Name the file once per pattern that matches it
			if matches(pattern, file) {
				found = append(found, pattern+": "+file)
			}
		}
	}

	// Require no build to read a file set aside
	if len(found) > 0 {
		t.Errorf("%s ASIDE sets aside files a build reads %v, want each outside the patterns", workflow, found)
	}
}

// The macOS driver's paths hold every file of the VM's code and image and each file only macOS builds, so a pull request
// that asks for the VM suite boots on macOS for any of them.
func TestTheMacOSDriverHoldsTheVMsCodeAndImage(t *testing.T) {
	patterns := named(t, "MACOS_DRIVER")

	// Look for each file among the patterns
	for _, file := range []string{
		"images/vm/provision.sh", "images/vm/rootfs/etc/default/grub.d/90-o3s.cfg", "internal/cli/vzrun.go",
		"internal/supervise/manager_darwin.go", "internal/vm/machine.go", "internal/vm/versions.env",
		"internal/vm/vz_darwin.go", "internal/vm/vz_darwin_test.go", "vz.entitlements",
	} {
		// Require the file to stand in the repository, so the list follows a rename
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(file))); err != nil {
			t.Errorf("stat %s = %v, want a file of the repository", file, err)
		}
		// Require a pattern to match it
		if !slices.ContainsFunc(patterns, func(pattern string) bool { return matches(pattern, file) }) {
			t.Errorf("MACOS_DRIVER = %v, want %s matched", patterns, file)
		}
	}
}

// A pattern's * matches across slashes the way the shell's [[ == ]] does, so a directory's pattern holds its tree.
func TestAPatternMatchesAcrossSlashes(t *testing.T) {
	pattern := "docs/architecture/*"

	got := matches(pattern, "docs/architecture/views/vm.yaml")

	// Require the nested file matched
	if !got {
		t.Errorf("matches(%q, docs/architecture/views/vm.yaml) = false, want true", pattern)
	}
}

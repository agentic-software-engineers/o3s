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

	"go.yaml.in/yaml/v3"
)

// root is the repository's root, where the module and the workflow live.
const root = "../.."

// workflow is the workflow whose ready job names the paths a change can touch and still leave the long suites out.
const workflow = root + "/.github/workflows/test.yaml"

// tui is the TUI's package, which the suites leave to its own tests and the merge queue.
const tui = "internal/tui/"

// systems are the systems o3s builds for, each with files of its own.
var systems = []string{"darwin", "linux", "windows"}

// aside hands back the patterns of the paths a change can touch and still leave the long suites out, as the ready
// job's state step names them in the given variables.
func aside(t *testing.T, names ...string) []string {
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
		// Take the patterns of each variable asked for
		for _, name := range names {
			patterns = append(patterns, strings.Fields(step.Env[name])...)
		}
	}
	// Stop when the step names no pattern
	if len(patterns) == 0 {
		t.Fatalf("Setup: %s's ready job names no patterns in %v in its state step", workflow, names)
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

// overlap names each file a build reads that a pattern sets aside, leaving out the files under the given prefixes.
func overlap(patterns, files, kept []string) []string {
	var found []string
	// Flag each file a build reads that a pattern sets aside
	for _, file := range files {
		// Leave the files under a prefix kept apart
		if slices.ContainsFunc(kept, func(prefix string) bool { return strings.HasPrefix(file, prefix) }) {
			continue
		}
		// Name the file a pattern matches
		for _, pattern := range patterns {
			// Name the file once per pattern that matches it
			if matches(pattern, file) {
				found = append(found, pattern+": "+file)
			}
		}
	}
	return found
}

// The paths a pull request can touch and still leave the long suites out hold no file a build or a test reads, apart
// from the TUI's, so a change the suites skip leaves the binary they run the way it was.
func TestTheSuitesSkipOnlyPathsNoBuildReads(t *testing.T) {
	patterns := aside(t, "ASIDE", "ASIDE_PULL_REQUEST")

	found := overlap(patterns, read(t), []string{tui})

	// Require no build to read a file set aside
	if len(found) > 0 {
		t.Errorf("%s ASIDE and ASIDE_PULL_REQUEST set aside files a build reads %v, want each outside the patterns", workflow, found)
	}
}

// The paths a merge group can touch and still leave the long suites out hold no file a build or a test reads, the
// TUI's among them, so the merge queue runs the suites on every change to the binary.
func TestTheQueueSkipsOnlyPathsNoBuildReads(t *testing.T) {
	patterns := aside(t, "ASIDE")

	found := overlap(patterns, read(t), nil)

	// Require no build to read a file set aside
	if len(found) > 0 {
		t.Errorf("%s ASIDE sets aside files a build reads %v, want each outside the patterns", workflow, found)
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

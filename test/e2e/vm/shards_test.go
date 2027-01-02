package vm_test

import (
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

// workflow is the workflow whose unix-macos job boots the suite, sharing it out over several macOS jobs.
const workflow = "../../../.github/workflows/test.yaml"

// shard is one entry of the unix-macos job's matrix, with the pattern go test -run takes for the tests it boots.
type shard struct {
	Runner string `yaml:"runner"`
	Shard  string `yaml:"shard"`
	Tests  string `yaml:"tests"`
}

// shards hands back the matrix entries of the unix-macos job that name the tests they run.
func shards(t *testing.T) []shard {
	t.Helper()
	data, err := os.ReadFile(workflow)
	// Stop when the workflow stays unread
	if err != nil {
		t.Fatalf("Setup: read %s = %v", workflow, err)
	}
	var doc struct {
		Jobs map[string]struct {
			Strategy struct {
				Matrix struct {
					Include []shard `yaml:"include"`
				} `yaml:"matrix"`
			} `yaml:"strategy"`
		} `yaml:"jobs"`
	}
	// Stop when the workflow holds no YAML
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("Setup: decode %s = %v", workflow, err)
	}
	var found []shard
	// Keep the entries that run a part of the suite
	for _, entry := range doc.Jobs["unix-macos"].Strategy.Matrix.Include {
		// Take the entry that names its tests
		if entry.Tests != "" {
			found = append(found, entry)
		}
	}
	return found
}

// suiteTests hands back the top-level tests of the files that build with the e2e tag alone, the ones go test runs in
// the suite.
func suiteTests(t *testing.T) []string {
	t.Helper()
	tagged := build.Default
	tagged.BuildTags = []string{"e2e"}
	pkg, err := tagged.ImportDir(".", 0)
	// Stop when the package stays unread
	if err != nil {
		t.Fatalf("Setup: read the package = %v", err)
	}
	var tests []string
	files := token.NewFileSet()
	// Read the tests of each file the suite alone builds
	for _, name := range append(pkg.TestGoFiles, pkg.XTestGoFiles...) {
		// Leave out a file every build takes
		if untagged, err := build.Default.MatchFile(".", name); err != nil || untagged {
			continue
		}
		file, err := parser.ParseFile(files, filepath.Join(".", name), nil, parser.SkipObjectResolution)
		// Stop when the file holds no Go
		if err != nil {
			t.Fatalf("Setup: parse %s = %v", name, err)
		}
		// Name each function go test runs as a test
		for _, decl := range file.Decls {
			// Take a top-level function whose name go test reads as a test's
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && isTest(fn.Name.Name) {
				tests = append(tests, fn.Name.Name)
			}
		}
	}
	return tests
}

// isTest reports whether go test reads the name as a test's, Test alone or followed by anything but a lower-case letter.
func isTest(name string) bool {
	rest, ok := strings.CutPrefix(name, "Test")
	// Accept Test alone and refuse every name with another start
	if !ok || rest == "" {
		return ok
	}
	first, _ := utf8.DecodeRuneInString(rest)
	return !unicode.IsLower(first)
}

// Every test of the suite runs in exactly one of the jobs that share it out, so each boots once per run.
func TestEveryTestOfTheSuiteRunsInExactlyOneShard(t *testing.T) {
	found := shards(t)
	tests := suiteTests(t)

	// Stop when the workflow shares nothing out
	if len(found) == 0 {
		t.Fatalf("%s names no unix-macos job that runs a part of the suite, want each test in a shard", workflow)
	}
	runs := map[string][]string{}
	// Match each shard's pattern against every test, as go test -run matches a top-level test
	for _, s := range found {
		// Require a pattern of top-level tests alone, which every shard runs whole
		if strings.Contains(s.Tests, "/") {
			t.Errorf("shard %s runs %q, want top-level tests alone", s.Shard, s.Tests)
			continue
		}
		pattern, err := regexp.Compile(s.Tests)
		// Name a pattern go test refuses
		if err != nil {
			t.Errorf("shard %s runs %q = %v, want a valid pattern", s.Shard, s.Tests, err)
			continue
		}
		matched := 0
		// Count each test the pattern runs
		for _, test := range tests {
			// Note the test in the shard
			if pattern.MatchString(test) {
				runs[test] = append(runs[test], s.Shard)
				matched++
			}
		}
		// Require a shard that boots a test
		if matched == 0 {
			t.Errorf("shard %s runs %q, which matches no test of %v", s.Shard, s.Tests, tests)
		}
	}

	// Require each test in one shard
	for _, test := range tests {
		// Name a test that runs in no shard or in several
		if len(runs[test]) != 1 {
			t.Errorf("%s runs in shards %v, want exactly one", test, runs[test])
		}
	}
}

// The suite holds the tests the shards run, so the guard checks the real list.
func TestTheSuiteHoldsTests(t *testing.T) {
	tests := suiteTests(t)

	// Require the files with the e2e tag to hold tests
	if len(tests) == 0 {
		t.Errorf("the suite holds no tests, want the VM tests")
	}
}

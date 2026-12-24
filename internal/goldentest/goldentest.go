// Package goldentest keeps the output of a test that shows many screens or paths in golden files of one key each, so
// changes to different keys touch different files.
package goldentest

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/exp/golden"
)

// File is the name a key's golden file takes: letters, digits, dots and dashes kept, each step of a path set apart by
// a tilde, and every other sign an underscore, so the name holds on every system.
func File(key string) string {
	var b strings.Builder
	// Keep or replace every sign of the key
	for _, r := range key {
		// Keep a sign every system takes, and stand the others for one
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-':
			b.WriteRune(r)
		case r == '/':
			b.WriteRune('~')
		default:
			b.WriteRune('_')
		}
	}
	return b.String()
}

// clashes are the file names two keys or more would share, on a system that ignores case too.
func clashes(outputs map[string]string) []string {
	seen := map[string]string{}
	var out []string
	// Name every key's file once
	for _, key := range slices.Sorted(maps.Keys(outputs)) {
		name := strings.ToLower(File(key))
		// Note a name another key takes
		if other, taken := seen[name]; taken {
			out = append(out, other+" and "+key)
		}
		seen[name] = key
	}
	return out
}

// RequireEach requires every output to equal its golden file, one file per key in the test's folder of testdata, and
// where the run writes the goldens afresh with -update, removes the files of keys that are gone.
func RequireEach(t *testing.T, outputs map[string]string) {
	t.Helper()
	// Stop at keys that would share a file
	if c := clashes(outputs); len(c) > 0 {
		t.Fatalf("keys share a golden file: %v", c)
	}
	kept := map[string]bool{}
	// Require every output in its own file
	for _, key := range slices.Sorted(maps.Keys(outputs)) {
		kept[File(key)+".golden"] = true
		t.Run(File(key), func(t *testing.T) {
			golden.RequireEqual(t, outputs[key])
		})
	}
	// Keep the files as they are where the run only reads them
	if f := flag.Lookup("update"); f == nil || f.Value.String() != "true" {
		return
	}
	dir := filepath.Join("testdata", t.Name())
	entries, _ := os.ReadDir(dir)
	// Remove every file of a key that is gone
	for _, e := range entries {
		// Remove a golden file no key takes
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".golden") && !kept[e.Name()] {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// JSON writes a value as JSON with the keys of its objects in order, an object for each level down to the depth
// given, and every entry at that depth whole on a line of its own.
func JSON(v any, depth int) string {
	raw, _ := json.Marshal(v)
	return entry(raw, depth, "") + "\n"
}

// entry writes one value: whole on its line at the depth's end, and as an object of one entry per line above it.
func entry(raw json.RawMessage, depth int, indent string) string {
	var fields map[string]json.RawMessage
	// Write a value whole at the depth's end, and one that is no object
	if depth == 0 || json.Unmarshal(raw, &fields) != nil {
		var b bytes.Buffer
		_ = json.Compact(&b, raw)
		return b.String()
	}
	// Write an empty object on one line
	if len(fields) == 0 {
		return "{}"
	}
	lines := make([]string, 0, len(fields))
	// Write every entry in the order of its key
	for _, k := range slices.Sorted(maps.Keys(fields)) {
		name, _ := json.Marshal(k)
		lines = append(lines, indent+"  "+string(name)+": "+entry(fields[k], depth-1, indent+"  "))
	}
	return "{\n" + strings.Join(lines, ",\n") + "\n" + indent + "}"
}

// RequireFile requires a file to hold the content given, and writes it afresh where the run asks for it with -update.
func RequireFile(t *testing.T, file, want string) {
	t.Helper()
	// Write the file afresh where the run asks for it
	if f := flag.Lookup("update"); f != nil && f.Value.String() == "true" {
		// Stop where the file fails to write
		if err := os.WriteFile(file, []byte(want), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(file)

	// Require the file to hold the content
	if err != nil || string(got) != want {
		t.Errorf("%s differs, run %s: %v", file, rerun(t), err)
	}
}

// rerun is the command that runs the test again and writes its files afresh, naming the test's package from the
// module's root, which a test finds above the package folder it runs in.
func rerun(t *testing.T) string {
	t.Helper()
	pkg := "."
	dir, err := os.Getwd()
	// Climb from the package folder to the folder that holds the module, up to the top of the file system
	for root := dir; err == nil; root = filepath.Dir(root) {
		// Name the package by its path from the module's root
		if _, statErr := os.Stat(filepath.Join(root, "go.mod")); statErr == nil {
			rel, _ := filepath.Rel(root, dir)
			pkg = "./" + filepath.ToSlash(rel)
			break
		}
		// Keep the package unnamed past the top of the file system
		if filepath.Dir(root) == root {
			break
		}
	}
	return fmt.Sprintf("go test %s -run '^%s$' -update", pkg, t.Name())
}

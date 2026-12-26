package sshagent

import (
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"maps"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The socket owner check and the peer check read on the same platforms, so every platform either reads both or turns
// both away.
func TestTheOwnerAndPeerChecksReadOnOnePlatformSet(t *testing.T) {
	out, err := exec.CommandContext(t.Context(), "go", "tool", "dist", "list").Output()
	// Stop when the toolchain lists no platforms
	if err != nil {
		t.Fatalf("Setup: go tool dist list: %v", err)
	}

	drift := map[string]bool{}
	// Build the package for every platform the toolchain knows
	for platform := range strings.FieldsSeq(string(out)) {
		goos, goarch, _ := strings.Cut(platform, "/")
		ctx := build.Default
		ctx.GOOS, ctx.GOARCH, ctx.CgoEnabled = goos, goarch, false
		pkg, err := ctx.ImportDir(".", 0)
		// Stop when the package fails to list its files for the platform
		if err != nil {
			t.Fatalf("Setup: list files for %s: %v", platform, err)
		}
		owner, peer := reads(t, pkg.GoFiles, "owned"), reads(t, pkg.GoFiles, "peerOwned")
		// Note a platform that reads one check and turns the other away
		if owner != peer {
			drift[goos] = true
		}
	}

	// Report every platform where the two checks part
	for _, goos := range slices.Sorted(maps.Keys(drift)) {
		t.Errorf("%s: the owner and peer checks read on different platforms", goos)
	}
}

// reads reports whether the function the files define under the name reads its input, rather than turning every
// input away.
func reads(t *testing.T, files []string, name string) bool {
	t.Helper()
	fset := token.NewFileSet()
	// Look through every file the platform builds
	for _, file := range files {
		f, err := parser.ParseFile(fset, filepath.Clean(file), nil, 0)
		// Stop when a file fails to parse
		if err != nil {
			t.Fatalf("Setup: parse %s: %v", file, err)
		}
		// Find the function under the name
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			// Pass over every other declaration
			if !ok || fn.Recv != nil || fn.Name.Name != name {
				continue
			}
			return !turnsAllAway(fn.Body)
		}
	}
	t.Fatalf("Setup: no file defines %s", name)
	return false
}

// turnsAllAway reports whether a body hands back ErrNotOwned and does nothing else.
func turnsAllAway(body *ast.BlockStmt) bool {
	// Read a body of more than one statement as one that reads its input
	if len(body.List) != 1 {
		return false
	}
	ret, ok := body.List[0].(*ast.ReturnStmt)
	// Read a body without a single result as one that reads its input
	if !ok || len(ret.Results) != 1 {
		return false
	}
	id, ok := ret.Results[0].(*ast.Ident)
	return ok && id.Name == "ErrNotOwned"
}

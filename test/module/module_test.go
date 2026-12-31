// Package module_test checks that the repository's commit makes a Go module others can fetch.
package module_test

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
	"golang.org/x/mod/zip"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// root is the repository's root, where the module lives.
const root = "../.."

// The commit packs into a module zip from the files git archives, the way the go command packs a version it fetches,
// so the module proxy and the checksum database can serve every release.
func TestTheCommitPacksAsAModule(t *testing.T) {
	top, err := filepath.Abs(root)
	// Stop when the root stays unresolved
	if err != nil {
		t.Fatalf("Setup: resolve the root = %v", err)
	}
	gomod, err := os.ReadFile(filepath.Join(top, "go.mod"))
	// Stop when the module file stays unread
	if err != nil {
		t.Fatalf("Setup: read go.mod = %v", err)
	}
	version := module.Version{Path: modfile.ModulePath(gomod), Version: "v" + fixture.Version}

	err = zip.CreateFromVCS(io.Discard, version, top, "HEAD", "")

	// Leave out a copy of the source that git keeps no commit of, such as one in the module cache
	if _, ok := errors.AsType[*zip.UnrecognizedVCSError](err); ok {
		t.Skipf("the source has no commit to pack: %v", err)
	}
	// Report each file the module zip turns away
	if err != nil {
		t.Errorf("CreateFromVCS(%s) = %v, want the commit packed", version, err)
	}
}

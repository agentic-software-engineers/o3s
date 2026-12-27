package stacktest

import (
	"os"
	"os/exec"
	"slices"
	"testing"
)

// userEnv is the environment the test binary starts in, before any test points its home or XDG folders elsewhere.
var userEnv = os.Environ()

// goBuild runs go build in this checkout with the user's own environment and the settings given, and hands back what
// it printed.
//
// Every build shares the user's module and build caches this way, and the folders a test makes for its home stay the
// test's own.
func goBuild(tb testing.TB, settings []string, args ...string) ([]byte, error) {
	tb.Helper()
	cmd := exec.CommandContext(tb.Context(), "go", append([]string{"build", "-buildvcs=false"}, args...)...)
	cmd.Dir = Repo(tb)
	cmd.Env = append(slices.Clone(userEnv), settings...)
	return cmd.CombinedOutput()
}

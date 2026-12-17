package supervise_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/supervise"
)

// childEnv marks the test binary run as the launched program, which prints a variable and ends with a code.
const childEnv = "O3S_LAUNCH_CHILD"

// TestMain runs the test binary as the launched program where the launch asks for it, and as the tests otherwise.
func TestMain(m *testing.M) {
	// Act as the launched program: print the carried variable and end with the code the arguments name
	if os.Getenv(childEnv) != "" {
		fmt.Printf("state %s\n", os.Getenv("XDG_STATE_HOME"))
		fmt.Fprintln(os.Stderr, "said on stderr")
		var code int
		_, _ = fmt.Sscan(os.Args[len(os.Args)-1], &code)
		os.Exit(code)
	}
	os.Exit(m.Run())
}

// The launch of a service runs its binary with its arguments, its variables and its output file.
func TestLaunchOfAServiceRunsItsBinary(t *testing.T) {
	s := aService(t)

	l := supervise.LaunchOf(s)

	want := supervise.Launch{Output: s.Output, Env: s.Env, Binary: s.Binary, Args: s.Args()}
	// Require the service's binary, arguments, variables and output
	if diff := cmp.Diff(want, l); diff != "" {
		t.Errorf("LaunchOf (-want +got):\n%s", diff)
	}
}

// The launcher reads back the launch its arguments carry, whatever the binary's own arguments hold.
func TestLaunchReadsBackFromItsFlags(t *testing.T) {
	l := supervise.Launch{Output: fixture.StateDir + "/host.out", Env: []string{"XDG_STATE_HOME=" + fixture.StateDir, "SSL_CERT_FILE=a=b"}, Binary: fixture.Binary, Args: []string{"--home", fixture.HomeName, "--", "--env"}}

	got, err := supervise.ParseLaunch(l.Flags())

	// Require the same launch back
	if diff := cmp.Diff(l, got); err != nil || diff != "" {
		t.Errorf("ParseLaunch(%q) = %v (-want +got):\n%s", l.Flags(), err, diff)
	}
}

// The launcher turns away arguments that name no binary, or a flag it lacks.
func TestParseLaunchRefusesArgumentsWithoutABinary(t *testing.T) {
	// Check every malformed line
	for _, args := range [][]string{{}, {"--output", "x"}, {"--output"}, {"--env", "NOEQUALS", "--", fixture.Binary}, {"--home", "x", "--", fixture.Binary}, {"--"}} {
		_, err := supervise.ParseLaunch(args)

		// Report a line taken as a launch
		if err == nil {
			t.Errorf("ParseLaunch(%q) = nil, want a failure", args)
		}
	}
}

// A launch runs the binary with the service's variables, appends what it says to the output file, and ends with the
// binary's own code.
func TestLaunchRunsTheBinaryWithItsVariablesAndOutput(t *testing.T) {
	self, err := os.Executable()
	// Stop when the test binary stays unknown
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Setenv(childEnv, "1")
	output := filepath.Join(t.TempDir(), "host.out")
	// Stop when the earlier output fails to appear
	if err := os.WriteFile(output, []byte("earlier\n"), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	l := supervise.Launch{Output: output, Env: []string{"XDG_STATE_HOME=" + fixture.StateDir}, Binary: self, Args: []string{"3"}}

	code, err := l.Run(t.Context())

	// Require the binary's own code
	if err != nil || code != 3 {
		t.Errorf("Run() = %d, %v, want 3", code, err)
	}
	want := "earlier\nstate " + fixture.StateDir + "\nsaid on stderr\n"
	// Require the earlier output kept and the binary's output after it
	if got := held(t, output); got != want {
		t.Errorf("output = %q, want %q", got, want)
	}
}

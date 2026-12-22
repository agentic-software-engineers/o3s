package supervise_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/supervise"
)

// childEnv marks the test binary run as the launched program, which prints a variable and ends with a code.
const childEnv = "O3S_LAUNCH_CHILD"

// countEnv names the file in which the launched program counts its runs, failing until its third.
const countEnv = "O3S_LAUNCH_COUNT"

// TestMain runs the test binary as the launched program where the launch asks for it, and as the tests otherwise.
func TestMain(m *testing.M) {
	// Act as the launched program: print the carried variable and end with the code the arguments name
	if os.Getenv(childEnv) != "" {
		// Fail until the count file holds the given number of runs, where the launch names one
		if count := os.Getenv(countEnv); count != "" {
			runs, _ := os.ReadFile(count) //nolint:gosec // the test names its own count file
			runs = append(runs, '.')
			_ = os.WriteFile(count, runs, 0o600) //nolint:gosec // the test names its own count file
			fmt.Printf("run %d\n", len(runs))
			// Succeed on the third run
			if len(runs) >= 3 {
				os.Exit(0)
			}
			os.Exit(1)
		}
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

	want := supervise.Launch{Output: s.Output, Env: s.Env, Binary: s.Binary, Args: s.Args(), Pause: supervise.RestartPause}
	// Require the service's binary, arguments, variables and output
	if diff := cmp.Diff(want, l); diff != "" {
		t.Errorf("LaunchOf (-want +got):\n%s", diff)
	}
}

// The launcher reads back the launch its arguments carry, whatever the binary's own arguments hold.
func TestLaunchReadsBackFromItsFlags(t *testing.T) {
	l := supervise.Launch{Output: fixture.StateDir + "/host.out", Env: []string{"XDG_STATE_HOME=" + fixture.StateDir, "SSL_CERT_FILE=a=b"}, Binary: fixture.Binary, Args: []string{"--home", fixture.HomeName, "--", "--env"}}

	got, err := supervise.ParseLaunch(l.Flags())
	l.Pause = supervise.RestartPause

	// Require the same launch back
	if diff := cmp.Diff(l, got); err != nil || diff != "" {
		t.Errorf("ParseLaunch(%q) = %v (-want +got):\n%s", l.Flags(), err, diff)
	}
}

// The launcher turns away arguments that name no binary, or a flag it lacks.
func TestParseLaunchRefusesArgumentsWithoutABinary(t *testing.T) {
	// Check every malformed line
	for _, args := range [][]string{{}, {"--output", "x"}, {"--output"}, {"--", fixture.Binary}, {"--env", "NOEQUALS", "--", fixture.Binary}, {"--home", "x", "--", fixture.Binary}, {"--"}} {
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

// Keep runs the binary again after each failure, a pause apart, until it ends with success.
func TestKeepRestartsTheBinaryAfterAFailure(t *testing.T) {
	self, err := os.Executable()
	// Stop when the test binary stays unknown
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	dir := t.TempDir()
	t.Setenv(childEnv, "1")
	t.Setenv(countEnv, filepath.Join(dir, "runs"))
	output := filepath.Join(dir, "host.out")
	l := supervise.Launch{Output: output, Binary: self, Pause: time.Millisecond}

	code, err := l.Keep(t.Context())

	// Require the success that ends the runs
	if err != nil || code != 0 {
		t.Errorf("Keep() = %d, %v, want 0", code, err)
	}
	// Require three runs, the first two failing
	if got, want := held(t, output), "run 1\nrun 2\nrun 3\n"; got != want {
		t.Errorf("output = %q, want %q", got, want)
	}
}

// Keep ends with the code of the last run once its context ends, rather than starting the binary again.
func TestKeepStopsOnceItsContextEnds(t *testing.T) {
	self, err := os.Executable()
	// Stop when the test binary stays unknown
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	t.Setenv(childEnv, "1")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	l := supervise.Launch{Output: filepath.Join(t.TempDir(), "host.out"), Binary: self, Args: []string{"4"}, Pause: time.Hour}

	code, err := l.Keep(ctx)

	// Require an end without a second run or the pause
	if err == nil && code == 0 {
		t.Errorf("Keep() = %d, %v, want the end of the context", code, err)
	}
}

// Keep runs the binary again after it fails to start, as when an upgrade replaces it, and notes each failure.
func TestKeepRetriesABinaryThatFailsToStart(t *testing.T) {
	self, err := os.Executable()
	// Stop when the test binary stays unknown
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	dir := t.TempDir()
	t.Setenv(childEnv, "1")
	output := filepath.Join(dir, "host.out")
	binary := filepath.Join(dir, filepath.Base(self))
	l := supervise.Launch{Output: output, Env: []string{"XDG_STATE_HOME=" + fixture.StateDir}, Binary: binary, Args: []string{"0"}, Pause: time.Millisecond}
	placed := make(chan error, 1)
	go func() { placed <- placeOnceNoted(output, self, binary) }()

	code, err := l.Keep(t.Context())

	// Stop when the binary failed to reach its place
	if err := <-placed; err != nil {
		t.Fatalf("Setup: %v", err)
	}
	// Require the success of the binary once it is in place
	if err != nil || code != 0 {
		t.Errorf("Keep() = %d, %v, want 0", code, err)
	}
	// Require a launcher note of the failed start before the binary's own output
	if got, want := held(t, output), "\nstate "+fixture.StateDir+"\nsaid on stderr\n"; !strings.HasPrefix(got, "o3sw: ") || !strings.HasSuffix(got, want) || len(got) == len(want) {
		t.Errorf("output = %q, want notes then %q", got, want)
	}
}

// placeOnceNoted copies the binary into its place once the output file holds the launcher's first note.
func placeOnceNoted(output, from, to string) error {
	// Wait for the note of the first failed start
	for {
		// Go on once the note is written
		if info, err := os.Stat(output); err == nil && info.Size() > 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	body, err := os.ReadFile(from)
	// Hand back a binary that fails to read
	if err != nil {
		return err
	}
	staged := to + ".new"
	// Hand back a copy that fails to write
	if err := os.WriteFile(staged, body, 0o700); err != nil { //nolint:gosec // the copy is the test's own binary, which runs
		return err
	}
	return os.Rename(staged, to)
}

// Every channel's binary in a folder finds the one launcher beside it.
func TestLauncherBesideEveryChannelsBinary(t *testing.T) {
	dir := t.TempDir()
	want := filepath.Join(dir, "o3sw.exe")
	// Check every channel's binary
	for _, name := range []string{"o3s.exe", "o3s-rc.exe", "o3s-" + fixture.Version + ".exe"} {
		got := supervise.LauncherBeside(filepath.Join(dir, name))

		// Report a launcher found elsewhere
		if got != want {
			t.Errorf("LauncherBeside(%s) = %s, want %s", name, got, want)
		}
	}
}

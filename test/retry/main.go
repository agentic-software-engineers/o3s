// Command retry runs go test with the arguments given and runs each failed test again on its own, up to a cap of
// attempts in all, so a test that passes on a later attempt passes the run and shows as flaky, in an annotation and in
// the job's summary, and a test that fails on every attempt fails the run. On a runner, each flaky test also joins
// flaky-tests.jsonl in the runner's temporary folder, one JSON object a line, for a later job to read.
//
// A run whose package stops short of its end, from a build failure, a panic or a timeout, or that finds a data race,
// fails without a retry, since its failed tests are then not all of its failures.
//
// Flags take the -name=value form, so every other word names a package.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// attempts is how often a failed test runs in all, the first run included.
const attempts = 3

// flakyFile is the name of the list of flaky tests in the runner's temporary folder.
const flakyFile = "flaky-tests.jsonl"

// event is one line of a go test -json stream.
type event struct {
	Action  string
	Package string
	Test    string
	Output  string
}

// test is a top-level test by its package and name.
type test struct {
	pkg  string
	name string
}

// flaky is one line of the list of flaky tests, naming the test and the attempt it passed on.
type flaky struct {
	Package string `json:"package"`
	Test    string `json:"test"`
	Attempt int    `json:"attempt"`
}

// result is what one go test run reports.
type result struct {
	passed []test
	failed []test
	// whole says every package ran to its end, so the failed tests are all of the run's failures.
	whole bool
}

// runner runs go test with the arguments given and writes its standard output to stdout.
type runner func(args []string, stdout io.Writer) error

func main() {
	os.Exit(exitCode())
}

// exitCode runs the tests the arguments name with retries and gives the exit code the job ends with.
func exitCode() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	summary := io.Discard
	// Write the summary of flaky tests to the job's summary where the job offers one
	if path := os.Getenv("GITHUB_STEP_SUMMARY"); path != "" {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		// Stop when the job's summary is out of reach
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer f.Close()
		summary = f
	}
	list := io.Discard
	// Add each flaky test to the runner's list, which every run of the job adds to
	if dir := os.Getenv("RUNNER_TEMP"); dir != "" {
		f, err := os.OpenFile(filepath.Join(dir, flakyFile), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		// Stop when the runner's temporary folder is out of reach
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer f.Close()
		list = f
	}
	goTest := func(args []string, stdout io.Writer) error {
		cmd := exec.CommandContext(ctx, "go", append([]string{"test"}, args...)...) //nolint:gosec // the job names the arguments go test runs with
		cmd.Stdout = stdout
		cmd.Stderr = os.Stderr
		return cmd.Run()
	}
	// Fail the job where a test failed on every attempt or a package stopped short
	if !run(os.Args[1:], goTest, os.Stdout, summary, list) {
		return 1
	}
	return 0
}

// run runs go test with args, and each failed test again on its own up to the cap of attempts, writes the log and the
// annotations to out, a line for each flaky test to summary and a JSON line for each to list, and says whether the run
// passed.
func run(args []string, goTest runner, out, summary, list io.Writer) bool {
	first, err := once(goTest, append([]string{"-json"}, args...), out)
	// Pass a run where every test passed the first time
	if err == nil && first.whole && len(first.failed) == 0 {
		return true
	}
	// Fail a run whose failures are more than the tests it names
	if !first.whole || len(first.failed) == 0 {
		return false
	}
	flags := retryFlags(args)
	ok := true
	wrote := false
	// Run each failed test again until it passes or the attempts run out
	for _, t := range first.failed {
		passedOn := 0
		// Run the test alone in its own package, uncached, with the first run's flags
		for attempt := 2; attempt <= attempts && passedOn == 0; attempt++ {
			fmt.Fprintf(out, "=== RETRY %s %s, attempt %d of %d\n", t.pkg, t.name, attempt, attempts)
			r, err := once(goTest, slices.Concat([]string{"-json"}, flags, []string{"-count=1", "-run=^" + regexp.QuoteMeta(t.name) + "$", t.pkg}), out)
			// Count the attempt as passing where the test passed and the package ran clean
			if err == nil && r.whole && slices.Contains(r.passed, t) {
				passedOn = attempt
			}
		}
		// Fail the run on a test that failed every attempt
		if passedOn == 0 {
			fmt.Fprintf(out, "::error title=Failed test::%s %s failed all %d attempts\n", t.pkg, t.name, attempts)
			ok = false
			continue
		}
		fmt.Fprintf(out, "::warning title=Flaky test::%s %s failed and then passed on attempt %d of %d\n", t.pkg, t.name, passedOn, attempts)
		// Head the summary's flaky tests once
		if !wrote {
			fmt.Fprintln(summary, "### Flaky tests")
			fmt.Fprintln(summary)
			wrote = true
		}
		fmt.Fprintf(summary, "- `%s` `%s` passed on attempt %d of %d\n", t.pkg, t.name, passedOn, attempts)
		_ = json.NewEncoder(list).Encode(flaky{Package: t.pkg, Test: t.name, Attempt: passedOn})
	}
	return ok
}

// retryFlags are the flags of the first run without its packages and the flags a retry sets itself.
func retryFlags(args []string) []string {
	var out []string
	// Keep every flag a retry leaves as it is
	for _, a := range args {
		// Leave out packages and the test filter and count a retry sets
		if !strings.HasPrefix(a, "-") || strings.HasPrefix(a, "-run=") || strings.HasPrefix(a, "-count=") {
			continue
		}
		out = append(out, a)
	}
	return out
}

// once runs go test once, writes its output to out as go test -v prints it, and reports its tests.
func once(goTest runner, args []string, out io.Writer) (result, error) {
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := goTest(args, pw)
		_ = pw.Close()
		done <- err
	}()
	r := parse(pr, out)
	_, _ = io.Copy(io.Discard, pr)
	return r, <-done
}

// parse reads a go test -json stream, writes each output line to out, and reports the run's top-level tests and
// whether every package ran to its end.
func parse(stream io.Reader, out io.Writer) result {
	var r result
	running := map[test]bool{}
	failed := map[string]bool{}
	halted := map[string]bool{}
	scanner := bufio.NewScanner(stream)
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	// Read the stream line by line as go test writes it
	for scanner.Scan() {
		var e event
		// Write a line that is no event as it is
		if err := json.Unmarshal(scanner.Bytes(), &e); err != nil {
			fmt.Fprintln(out, scanner.Text())
			continue
		}
		t := test{pkg: e.Package, name: e.Test}
		top := e.Test != "" && !strings.Contains(e.Test, "/")
		// Follow each top-level test from its start to its end, and each package to its end
		switch {
		case e.Action == "output" || e.Action == "build-output":
			fmt.Fprint(out, e.Output)
			// Mark a package that panicked or found a data race as stopped short
			if strings.HasPrefix(e.Output, "panic: ") || e.Output == "WARNING: DATA RACE\n" {
				halted[e.Package] = true
			}
		case e.Action == "build-fail":
			halted[e.Package] = true
		case e.Action == "run" && top:
			running[t] = true
		case (e.Action == "pass" || e.Action == "skip") && top:
			delete(running, t)
			r.passed = append(r.passed, t)
		case e.Action == "fail" && top:
			delete(running, t)
			r.failed = append(r.failed, t)
		case e.Action == "fail" && e.Test == "":
			failed[e.Package] = true
		}
	}
	// Mark a package with a test still running at its end as stopped short
	for t := range running {
		halted[t.pkg] = true
	}
	r.whole = scanner.Err() == nil && len(halted) == 0
	// Mark a package that failed without a failed test as stopped short
	for pkg := range failed {
		r.whole = r.whole && slices.ContainsFunc(r.failed, func(t test) bool { return t.pkg == pkg })
	}
	return r
}

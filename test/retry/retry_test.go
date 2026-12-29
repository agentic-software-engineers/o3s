package main

import (
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
)

// suite is the package the runs of these tests report on.
const suite = "example.com/suite"

// errFailed is the error go test ends with when a test or a package fails.
var errFailed = errors.New("exit status 1")

// step is one event of a go test -json stream.
type step struct {
	Action  string `json:",omitempty"`
	Package string `json:",omitempty"`
	Test    string `json:",omitempty"`
	Output  string `json:",omitempty"`
}

// fake stands in for go test: each call writes the next stream of events, in the order given, and fails where the
// stream holds a failure.
type fake struct {
	streams [][]step
	calls   [][]string
}

// goTest writes the next stream to stdout, and the last one again once every other ran.
func (f *fake) goTest(args []string, stdout io.Writer) error {
	f.calls = append(f.calls, args)
	stream := f.streams[min(len(f.calls), len(f.streams))-1]
	enc := json.NewEncoder(stdout)
	failed := false
	// Write each event the way go test -json does, one object a line
	for _, s := range stream {
		failed = failed || s.Action == "fail" || s.Action == "build-fail"
		_ = enc.Encode(s)
	}
	// Fail the way go test does when a test or the package failed
	if failed {
		return errFailed
	}
	return nil
}

// passing is the stream of a run where every test passes.
func passing(tests ...string) []step {
	out := []step{{Action: "start", Package: suite}}
	// Run and pass each test
	for _, name := range tests {
		out = append(out,
			step{Action: "run", Package: suite, Test: name},
			step{Action: "output", Package: suite, Test: name, Output: "=== RUN   " + name + "\n"},
			step{Action: "pass", Package: suite, Test: name})
	}
	return append(out, step{Action: "pass", Package: suite})
}

// failing is the stream of a run where the tests named fail and every other passes.
func failing(failed []string, tests ...string) []step {
	out := []step{{Action: "start", Package: suite}}
	// Run each test and end it the way the run ends it
	for _, name := range tests {
		action := "pass"
		// Fail the tests the run fails
		if slices.Contains(failed, name) {
			action = "fail"
		}
		out = append(out,
			step{Action: "run", Package: suite, Test: name},
			step{Action: "output", Package: suite, Test: name, Output: "--- " + strings.ToUpper(action) + ": " + name + "\n"},
			step{Action: action, Package: suite, Test: name})
	}
	return append(out, step{Action: "fail", Package: suite})
}

// A test that fails and then passes on a later attempt passes the run.
func TestATestThatPassesOnALaterAttemptPassesTheRun(t *testing.T) {
	f := &fake{streams: [][]step{failing([]string{"TestSecond"}, "TestFirst", "TestSecond"), passing("TestSecond")}}

	ok := run([]string{"-v", "./..."}, f.goTest, io.Discard, io.Discard, io.Discard)

	// Require the run to pass
	if !ok {
		t.Errorf("run() = false, want true")
	}
}

// A test that passes only on a later attempt shows as flaky in an annotation and in the job's summary.
func TestATestThatPassesOnALaterAttemptShowsAsFlaky(t *testing.T) {
	f := &fake{streams: [][]step{failing([]string{"TestSecond"}, "TestFirst", "TestSecond"), passing("TestSecond")}}
	var out, summary strings.Builder

	run([]string{"-v", "./..."}, f.goTest, &out, &summary, io.Discard)

	// Require a warning annotation naming the test
	if !strings.Contains(out.String(), "::warning title=Flaky test::"+suite+" TestSecond") {
		t.Errorf("log = %q, want a flaky warning for TestSecond", out.String())
	}
	// Require a summary line naming the test and its passing attempt
	if !strings.Contains(summary.String(), "`TestSecond` passed on attempt 2 of 3") {
		t.Errorf("summary = %q, want a flaky line for TestSecond", summary.String())
	}
}

// A test that passes only on a later attempt joins the list of flaky tests, one JSON object a line.
func TestATestThatPassesOnALaterAttemptJoinsTheFlakyList(t *testing.T) {
	f := &fake{streams: [][]step{failing([]string{"TestSecond"}, "TestFirst", "TestSecond"), passing("TestSecond")}}
	var flaky strings.Builder

	run([]string{"-v", "./..."}, f.goTest, io.Discard, io.Discard, &flaky)

	want := `{"package":"` + suite + `","test":"TestSecond","attempt":2}` + "\n"
	// Require one line naming the test, its package and its passing attempt
	if flaky.String() != want {
		t.Errorf("flaky list = %q, want %q", flaky.String(), want)
	}
}

// A test that fails on every attempt stays off the list of flaky tests.
func TestATestThatFailsEveryAttemptStaysOffTheFlakyList(t *testing.T) {
	f := &fake{streams: [][]step{failing([]string{"TestSecond"}, "TestFirst", "TestSecond"), failing([]string{"TestSecond"}, "TestSecond")}}
	var flaky strings.Builder

	run([]string{"-v", "./..."}, f.goTest, io.Discard, io.Discard, &flaky)

	// Require an empty list
	if flaky.Len() != 0 {
		t.Errorf("flaky list = %q, want it empty", flaky.String())
	}
}

// A test that fails on every attempt fails the run after the cap of attempts.
func TestATestThatFailsEveryAttemptFailsTheRun(t *testing.T) {
	f := &fake{streams: [][]step{failing([]string{"TestSecond"}, "TestFirst", "TestSecond"), failing([]string{"TestSecond"}, "TestSecond")}}
	var out strings.Builder

	ok := run([]string{"-v", "./..."}, f.goTest, &out, io.Discard, io.Discard)

	// Require the run to fail
	if ok {
		t.Errorf("run() = true, want false")
	}
	// Require exactly the cap of attempts
	if len(f.calls) != 3 {
		t.Errorf("go test ran %d times, want 3", len(f.calls))
	}
	// Require an error annotation naming the test
	if !strings.Contains(out.String(), "::error title=Failed test::"+suite+" TestSecond") {
		t.Errorf("log = %q, want a failed-test error for TestSecond", out.String())
	}
}

// A retry runs only the failed test, in its own package, uncached, with the flags of the first run.
func TestARetryRunsOnlyTheFailedTestInItsPackage(t *testing.T) {
	f := &fake{streams: [][]step{failing([]string{"TestSecond"}, "TestFirst", "TestSecond"), passing("TestSecond")}}

	run([]string{"-tags=e2e", "-count=1", "-run=TestFirst|TestSecond", "-v", "./...", "./other/..."}, f.goTest, io.Discard, io.Discard, io.Discard)

	want := []string{"-json", "-tags=e2e", "-v", "-count=1", "-run=^TestSecond$", suite}
	// Require the second call to name the failed test and its package alone
	if len(f.calls) != 2 || !slices.Equal(f.calls[1], want) {
		t.Errorf("go test calls = %q, want the second to be %q", f.calls, want)
	}
}

// A passing run runs go test once and shows no flaky test.
func TestAPassingRunRunsOnceAndShowsNoFlakyTest(t *testing.T) {
	f := &fake{streams: [][]step{passing("TestFirst", "TestSecond")}}
	var out, summary, flaky strings.Builder

	ok := run([]string{"-v", "./..."}, f.goTest, &out, &summary, &flaky)

	// Require the run to pass after one call
	if !ok || len(f.calls) != 1 {
		t.Errorf("run() = %v after %d calls, want true after 1", ok, len(f.calls))
	}
	// Require no flaky warning, an empty summary and an empty list
	if strings.Contains(out.String(), "::warning") || summary.Len() != 0 || flaky.Len() != 0 {
		t.Errorf("log = %q, summary = %q, flaky list = %q, want none to name a flaky test", out.String(), summary.String(), flaky.String())
	}
}

// The log shows every test's output the way go test -v prints it.
func TestTheLogShowsEveryTestsOutput(t *testing.T) {
	f := &fake{streams: [][]step{passing("TestFirst", "TestSecond")}}
	var out strings.Builder

	run([]string{"-v", "./..."}, f.goTest, &out, io.Discard, io.Discard)

	// Require each test's output in the log, as plain text
	if !strings.Contains(out.String(), "=== RUN   TestFirst\n=== RUN   TestSecond\n") {
		t.Errorf("log = %q, want the output of both tests", out.String())
	}
}

// A package that fails to build fails the run without a retry.
func TestAPackageThatFailsToBuildFailsWithoutARetry(t *testing.T) {
	f := &fake{streams: [][]step{{
		{Action: "build-output", Package: suite, Output: "suite.go:1: syntax error\n"},
		{Action: "build-fail", Package: suite},
		{Action: "fail", Package: suite},
	}}}

	ok := run([]string{"-v", "./..."}, f.goTest, io.Discard, io.Discard, io.Discard)

	// Require the run to fail after one call
	if ok || len(f.calls) != 1 {
		t.Errorf("run() = %v after %d calls, want false after 1", ok, len(f.calls))
	}
}

// A test that never ends, the way a timeout stops a package, fails the run without a retry.
func TestATestThatNeverEndsFailsWithoutARetry(t *testing.T) {
	f := &fake{streams: [][]step{{
		{Action: "run", Package: suite, Test: "TestFirst"},
		{Action: "run", Package: suite, Test: "TestSecond"},
		{Action: "fail", Package: suite, Test: "TestFirst"},
		{Action: "output", Package: suite, Output: "panic: test timed out after 1m0s\n"},
		{Action: "fail", Package: suite},
	}}}

	ok := run([]string{"-v", "./..."}, f.goTest, io.Discard, io.Discard, io.Discard)

	// Require the run to fail after one call
	if ok || len(f.calls) != 1 {
		t.Errorf("run() = %v after %d calls, want false after 1", ok, len(f.calls))
	}
}

// A data race fails the run without a retry, since a later attempt can pass by chance alone.
func TestADataRaceFailsWithoutARetry(t *testing.T) {
	stream := failing([]string{"TestSecond"}, "TestFirst", "TestSecond")
	stream = slices.Insert(stream, 1, step{Action: "output", Package: suite, Test: "TestSecond", Output: "WARNING: DATA RACE\n"})
	f := &fake{streams: [][]step{stream, passing("TestSecond")}}

	ok := run([]string{"-race", "./..."}, f.goTest, io.Discard, io.Discard, io.Discard)

	// Require the run to fail after one call
	if ok || len(f.calls) != 1 {
		t.Errorf("run() = %v after %d calls, want false after 1", ok, len(f.calls))
	}
}

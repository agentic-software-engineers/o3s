package main

import (
	"os"
	"regexp"
	"time"

	"github.com/rogpeppe/go-internal/testscript"
)

// hostCmds are the script commands that wait for the home's host process.
var hostCmds = map[string]func(ts *testscript.TestScript, neg bool, args []string){
	"hostanswers": cmdHostAnswers,
	"waitgrep":    cmdWaitGrep,
}

// answerTime is how long a host process may take to answer, the proxy's CA it makes on a first start among it.
const answerTime = time.Minute

// cmdHostAnswers waits for the host process of the home --home names, or of the working folder's home, to answer on
// its control socket: hostanswers [--home NAME].
func cmdHostAnswers(ts *testscript.TestScript, _ bool, args []string) {
	deadline := time.Now().Add(answerTime)
	// Ask again until the process answers or the time runs out
	for ts.Exec("o3s", append(args, "host", "status")...) != nil {
		// Stop once the process has had time enough to answer
		if time.Now().After(deadline) {
			ts.Fatalf("the host process stays silent")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// cmdWaitGrep waits for a file to hold a line that matches a pattern, as a step the host process takes on its own
// writes it a moment after it answers: waitgrep PATTERN FILE.
func cmdWaitGrep(ts *testscript.TestScript, _ bool, args []string) {
	// Turn away a call other than a pattern and a file
	if len(args) != 2 {
		ts.Fatalf("usage: waitgrep PATTERN FILE")
	}
	pattern := regexp.MustCompile("(?m)" + args[0])
	deadline := time.Now().Add(answerTime)
	// Read the file again until a line matches or the time runs out
	for {
		data, _ := os.ReadFile(ts.MkAbs(args[1]))
		// End the wait once a line matches
		if pattern.Match(data) {
			return
		}
		// Stop once the step has had time enough to show
		if time.Now().After(deadline) {
			ts.Fatalf("%s holds no line matching %s:\n%s", args[1], args[0], data)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

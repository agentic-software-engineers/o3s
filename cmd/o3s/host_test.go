package main

import (
	"time"

	"github.com/rogpeppe/go-internal/testscript"
)

// hostCmds are the script commands that wait for the home's host process.
var hostCmds = map[string]func(ts *testscript.TestScript, neg bool, args []string){
	"hostanswers": cmdHostAnswers,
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

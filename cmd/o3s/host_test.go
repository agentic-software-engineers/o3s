package main

import (
	"time"

	"github.com/rogpeppe/go-internal/testscript"
)

// hostCmds are the script commands that wait for the home's host process.
var hostCmds = map[string]func(ts *testscript.TestScript, neg bool, args []string){
	"hostanswers": cmdHostAnswers,
}

// cmdHostAnswers waits for the home's host process to answer on its control socket.
func cmdHostAnswers(ts *testscript.TestScript, _ bool, _ []string) {
	deadline := time.Now().Add(10 * time.Second)
	// Ask again until the process answers or the time runs out
	for ts.Exec("o3s", "host", "status") != nil {
		// Stop once the process has had time enough to answer
		if time.Now().After(deadline) {
			ts.Fatalf("the host process stays silent")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

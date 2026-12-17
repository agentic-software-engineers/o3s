//go:build windows

// Command o3sw runs a program of o3s's own on Windows without a window, for the service manager that starts the
// home's host process at logon: it sets the variables the launch names, appends the program's output to its file,
// and ends with the program's own code, so the manager's restart on failure follows the program.
package main

import (
	"context"
	"os"

	"github.com/agentic-software-engineers/o3s/internal/supervise"
)

// badArgs is the code for arguments that name no program, which the manager records as the task's result.
const badArgs = 2

func main() {
	l, err := supervise.ParseLaunch(os.Args[1:])
	// End with the code for arguments that name no program
	if err != nil {
		os.Exit(badArgs)
	}
	code, err := l.Run(context.Background())
	// End with a failure where the program fails to start
	if err != nil {
		os.Exit(1)
	}
	os.Exit(code)
}

//go:build windows

// Command o3sw runs a program of o3s's own on Windows without a window, for the service manager that starts the
// home's host process at logon: it sets the variables the launch names, appends the program's output to its file,
// runs the program again after a failure, and ends every process the program started once the launcher ends.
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
	// End where the program's processes would outlive the launcher
	if err := supervise.BindChildren(); err != nil {
		l.Note("o3sw: " + err.Error())
		os.Exit(1)
	}
	code, err := l.Keep(context.Background())
	// Say why the program failed to start
	if err != nil {
		l.Note("o3sw: " + err.Error())
		os.Exit(1)
	}
	os.Exit(code)
}

// Package vmstate names where a home's VM stands, apart from the code that runs VMs, so every view of a home reads
// it on any platform.
package vmstate

import "github.com/agentic-software-engineers/o3s/internal/status"

// State is where a home's VM stands, as every command that shows or takes the VM reads it.
type State string

// The states a home's VM is in.
const (
	// Absent is a home whose VM the manager lacks, gone or yet to be made.
	Absent State = "absent"
	// Unfinished is a VM that o3s init started making and has yet to finish.
	Unfinished State = "unfinished"
	// Stopped is a finished VM at rest.
	Stopped State = "stopped"
	// Running is a finished VM that runs.
	Running State = "running"
)

// Word is the state a VM is in as every screen names it.
func (s State) Word() status.Word {
	// Name each state of the VM by its word
	switch s {
	case Absent:
		return status.Absent
	case Unfinished:
		return status.Unfinished
	case Stopped:
		return status.Stopped
	case Running:
		return status.Running
	}
	return status.Unknown
}

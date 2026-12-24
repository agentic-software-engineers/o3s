// Package status names the states the menu and the commands show, each by the one word it goes by everywhere.
package status

// Word is a state by the one word it goes by, piped, in a sentence and on every screen.
type Word string

// The states o3s shows, sorted by their word.
const (
	// Absent is a VM the machine lacks, gone or yet to be made.
	Absent Word = "absent"
	// Allowed is an approval the user granted, open until its time runs out.
	Allowed Word = "allowed"
	// Denied is an approval the user refused, or one that went unanswered until its time ran out.
	Denied Word = "denied"
	// Done is a run whose every command succeeded.
	Done Word = "done"
	// Ended is an approval the user granted whose time has run out.
	Ended Word = "ended"
	// Expired is a host whose end time has come.
	Expired Word = "expired"
	// Failed is a run a command ended in failure.
	Failed Word = "failed"
	// Installed is a feature the cage installs.
	Installed Word = "installed"
	// Invalid is a line of text that breaks the rule of its field.
	Invalid Word = "invalid"
	// Loading is something on its way.
	Loading Word = "loading"
	// Missing is something the machine needs and lacks.
	Missing Word = "missing"
	// Pending is a step of a run yet to start.
	Pending Word = "pending"
	// Ready is something the machine needs and has, other than a program it installs.
	Ready Word = "ready"
	// Running is a part of the stack, or a VM, that runs.
	Running Word = "running"
	// Set is a secret that holds its value.
	Set Word = "set"
	// Stopped is a part of the stack, or a VM, at rest.
	Stopped Word = "stopped"
	// Unfinished is a VM that o3s init started making and has yet to finish.
	Unfinished Word = "unfinished"
	// Unknown is a part of the stack whose state stays out of reach.
	Unknown Word = "unknown"
	// Valid is a line of text its field takes.
	Valid Word = "valid"
	// Waiting is a secret that waits for its value.
	Waiting Word = "waiting"
	// Working is the step of a run in progress.
	Working Word = "working"
)

// All are every state, sorted by their word.
var All = []Word{Absent, Allowed, Denied, Done, Ended, Expired, Failed, Installed, Invalid, Loading, Missing, Pending, Ready, Running, Set, Stopped, Unfinished, Unknown, Valid, Waiting, Working}

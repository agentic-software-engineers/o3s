// Package jobcall is the cage's side of a call for a host job: the ask, the frames of the host's answer, and the call
// that sends the one and takes the others. The cage names the job, its project and the commit it pins, and sends the
// commit as a git bundle. The host hands back the job's redacted log, its returns and its exit code.
package jobcall

// Program is the name the job command answers to in the cage.
const Program = "o3s-job"

// Ask is what the cage sends ahead of its bundle: the job by its name, the project it runs in, the commit it pins, and
// the bundle's size in bytes.
type Ask struct {
	// Job is the job's name in the home's settings.
	Job string `json:"job"`
	// Project is the project by its host, owner and name, as its origin names it.
	Project string `json:"project"`
	// Commit is the full ID of the commit the job runs at.
	Commit string `json:"commit"`
	// Size is how many bytes of bundle follow the ask.
	Size int64 `json:"size"`
}

// Frame is one piece of the host's answer: a line of the job's log, a file it hands back, or the end of the call with
// the job's exit code and the failure that ended it.
type Frame struct {
	Log    string `json:"log,omitempty"`
	Return *File  `json:"return,omitempty"`
	Exit   *int   `json:"exit,omitempty"`
	Error  string `json:"error,omitempty"`
}

// File is a file the job hands back, by its path in the checkout.
type File struct {
	Path string `json:"path"`
	Data []byte `json:"data"`
}

// Package jobhost answers the cage's calls for a host job. The host proves the cage's commit against the origin of the
// project the job's policy names, asks the user for each step the policy names, runs the job, and hands the cage the
// job's redacted log and its returns alone, each stream within its bound.
package jobhost

import (
	"errors"
	"fmt"
)

// Bounds are the most bytes each stream of a call carries, and a bound left at zero takes its default.
type Bounds struct {
	// Bundle bounds the bundle the cage sends.
	Bundle int64
	// Returns bounds the files the job hands back, all together.
	Returns int64
	// Log bounds the log the cage receives.
	Log int64
}

// The bounds a call keeps to where the options leave them at zero.
const (
	defaultBundle  = 512 << 20
	defaultReturns = 64 << 20
	defaultLog     = 16 << 20
)

// orDefaults fills every bound left at zero with its default.
func (b Bounds) orDefaults() Bounds {
	// Take the bundle's default where the bound is unset
	if b.Bundle <= 0 {
		b.Bundle = defaultBundle
	}
	// Take the returns' default where the bound is unset
	if b.Returns <= 0 {
		b.Returns = defaultReturns
	}
	// Take the log's default where the bound is unset
	if b.Log <= 0 {
		b.Log = defaultLog
	}
	return b
}

var (
	// ErrDenied marks a step of the job the user or the approval's timeout denied.
	ErrDenied = errors.New("the approval was denied")
	// ErrOtherProject marks a call that names another project than the one the job's policy runs it in.
	ErrOtherProject = errors.New("the job runs in another project")
	// ErrUnknownProject marks a project the home's workspace lists nowhere.
	ErrUnknownProject = errors.New("the home's workspace lists no such project")
	// ErrUnbundled marks a commit the cage's bundle holds under none of its refs.
	ErrUnbundled = errors.New("the bundle holds no such commit")
	// ErrNotMain marks a checkout of a job from main at another commit than the head of origin's main.
	ErrNotMain = errors.New("the checkout is not at the head of origin's main")
	// ErrBundleTooLarge marks a bundle past its bound.
	ErrBundleTooLarge = errors.New("the bundle passes its bound")
	// ErrReturnsTooLarge marks returns past their bound.
	ErrReturnsTooLarge = errors.New("the returns pass their bound")
	// ErrLogTooLarge marks a log past its bound, the rest of which stays on the host.
	ErrLogTooLarge = errors.New("the log passes its bound, and the rest stays on the host")
	// ErrRunning marks a call for a job that runs already, each job running once at a time.
	ErrRunning = errors.New("the job runs already")
	// ErrHungUp marks a cage that ended the call while the job ran.
	ErrHungUp = errors.New("the cage ended the call")
	// ErrStalled marks a cage that read the host's answer too slowly, the rest of which stays on the host.
	ErrStalled = errors.New("the cage reads the answer too slowly")
	// ErrNoRunner marks a home whose machine runs no host jobs.
	ErrNoRunner = errors.New("this home runs no host jobs")
)

// bounded names a bound that a stream passed, with the bound in bytes.
func bounded(err error, bound int64) error {
	return fmt.Errorf("%w of %d bytes", err, bound)
}

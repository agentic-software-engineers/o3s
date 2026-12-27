//go:build !unix

package main

import "github.com/rogpeppe/go-internal/testscript"

// hostJobs serves no jobs on a system whose job service answers in the cage alone, where the job script skips.
func hostJobs(*testscript.Env) error {
	return nil
}

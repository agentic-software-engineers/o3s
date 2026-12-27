//go:build !cgo

package vm

import (
	"errors"
	"log"
)

// errNoCgo marks an o3s built without cgo, which reaches Apple's Virtualization framework.
var errNoCgo = errors.New("this o3s is built without cgo, which runs a home's VM in Apple's Virtualization framework")

// boot reports that this o3s lacks the framework.
func boot(vzSpec, *log.Logger) (vzVM, error) { return nil, errNoCgo }

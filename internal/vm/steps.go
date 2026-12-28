package vm

import (
	"context"

	"github.com/agentic-software-engineers/o3s/internal/report"
)

// The steps that make a VM, which a driver reports as it takes them: the base image downloaded and unpacked the first
// time, and the VM's own disks made from it.
var (
	// ImageStep downloads the base image, its bytes counted towards the size the release names.
	ImageStep = report.Planned{Key: "image", Title: "Download the VM image"}
	// UnpackStep unpacks the downloaded base image.
	UnpackStep = report.Planned{Key: "unpack", Title: "Unpack the VM image"}
	// MakeStep makes the VM's folder, keys, seed and disks.
	MakeStep = report.Planned{Key: "vm", Title: "Make the VM"}
)

// MakeSteps are the steps a driver reports as it makes a VM, in the order it takes them.
var MakeSteps = []report.Planned{ImageStep, UnpackStep, MakeStep}

// begin starts a step of making a VM on the reporter the context carries.
func begin(ctx context.Context, step report.Planned) {
	report.From(ctx).Start(step.Key, step.Title)
}

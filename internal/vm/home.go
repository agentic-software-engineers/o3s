package vm

import (
	"context"
	"io"
	"path/filepath"
	"strings"
)

// releaseDir is where the VM keeps the files that install o3s in it.
const releaseDir = "/tmp/o3s-release"

// Install puts o3s into a home's VM from a folder of release files, with the installer a bare machine runs.
func (l Lima) Install(ctx context.Context, name, bundle string, out io.Writer) error {
	// Hand back release files that fail to reach the VM
	if err := l.run(ctx, nil, out, out, "copy", "-r", bundle, name+":"+filepath.ToSlash(filepath.Dir(releaseDir))+"/"); err != nil {
		return err
	}
	return l.Exec(ctx, name, nil, out, out, "O3S_RELEASE_URL=file://"+releaseDir, "sh", releaseDir+"/install.sh")
}

// Installed reports whether a home's VM runs o3s at a given version.
func (l Lima) Installed(ctx context.Context, name, version string) bool {
	var out strings.Builder
	err := l.Exec(ctx, name, nil, &out, io.Discard, "o3s", "--version")
	return err == nil && strings.TrimSpace(out.String()) == "o3s version "+version
}

// Init makes the home inside a home's VM, the VM's one home under the default name, with its output on out.
func (l Lima) Init(ctx context.Context, name string, in io.Reader, out, errOut io.Writer) error {
	return l.Exec(ctx, name, in, out, errOut, "o3s", "init", "--guest")
}

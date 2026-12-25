package job

import (
	"archive/tar"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
)

// A step finds the stream the files go back on closed, so it writes nothing into what the host reads.
func TestTheEntryKeepsTheReturnStreamFromTheSteps(t *testing.T) {
	// Run the entry where it runs, on Linux with the system's CA bundle
	if _, err := os.Stat("/etc/ssl/certs/ca-certificates.crt"); runtime.GOOS != "linux" || err != nil || os.Geteuid() == 0 {
		t.Skip("the entry runs on Linux with the system's CA bundle, as a user other than root")
	}
	script := filepath.Join(t.TempDir(), "job.sh")
	// Stop when the entry stays unwritten
	if err := os.WriteFile(script, entry, 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	var in bytes.Buffer
	tw := tar.NewWriter(&in)
	files := map[string]string{"o3s/env": "", "o3s/steps": "echo " + fixture.Message + " >&3\x00", "o3s/returns": "", "o3s/dir": ".", "o3s/ca.crt": "", "src/.keep": ""}
	// Write every file of the input
	for _, name := range sortedKeys(files) {
		_ = writeFile(tw, name, []byte(files[name]))
	}
	_ = tw.Close()
	var out bytes.Buffer
	cmd := exec.CommandContext(t.Context(), "bash", script, filepath.Join(t.TempDir(), "job"), fixture.CageUser)
	cmd.Stdin, cmd.Stdout = &in, &out

	_ = cmd.Run()

	// Require the return stream free of the step's output
	if strings.Contains(out.String(), fixture.Message) {
		t.Errorf("return stream %q holds the step's output", out.String())
	}
}

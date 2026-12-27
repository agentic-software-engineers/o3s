package jobcall_test

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/jobcall"
)

// A file the host hands back at a path outside the checkout stays unwritten, and the call names it.
func TestCallKeepsReturnsInsideTheCheckout(t *testing.T) {
	dir := t.TempDir()
	checkout := filepath.Join(dir, fixture.JobDir)
	// Stop on a checkout that stays unmade
	if err := os.Mkdir(checkout, 0o750); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	root, err := os.OpenRoot(checkout)
	// Stop on a checkout that fails to open
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	defer root.Close()
	escaping := "../" + fixture.EncryptedState
	cage, host := net.Pipe()
	defer cage.Close()
	go func() {
		defer host.Close()
		r := bufio.NewReader(host)
		_, _ = r.ReadString('\n')
		_, _ = io.CopyN(io.Discard, r, int64(len(fixture.Commit)))
		enc := json.NewEncoder(host)
		code := 0
		_ = enc.Encode(jobcall.Frame{Return: &jobcall.File{Path: escaping, Data: []byte(fixture.SecretValue)}})
		_ = enc.Encode(jobcall.Frame{Exit: &code})
	}()
	a := jobcall.Ask{Job: fixture.Job, Project: fixture.Project, Commit: fixture.Commit, Size: int64(len(fixture.Commit))}

	code, err := jobcall.Call(t.Context(), cage, a, strings.NewReader(fixture.Commit), io.Discard, root)

	_, statErr := os.Stat(filepath.Join(dir, fixture.EncryptedState))
	// Require the call failed by the path, with nothing written beside the checkout
	if code == 0 || err == nil || !strings.Contains(err.Error(), escaping) || !os.IsNotExist(statErr) {
		t.Errorf("Call() = %d, %v, file beside the checkout %v, want the path turned away", code, err, statErr)
	}
}

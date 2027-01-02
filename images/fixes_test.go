package images_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// lists writes a package list per name, one "package<TAB>version" per line, and hands back each file's path.
func lists(t *testing.T, contents map[string][]string) map[string]string {
	t.Helper()
	dir := t.TempDir()
	paths := map[string]string{}
	// Write each list
	for name, lines := range contents {
		path := filepath.Join(dir, name)
		// Stop when the list fails to write
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatalf("Setup: %v", err)
		}
		paths[name] = path
	}
	return paths
}

// A new build carries a security fix where a package moves from below a version the security pocket publishes to it or
// past it, the later version of the -updates pocket and a new kernel's meta package included, and carries none for a
// package that stays, that stays below the fix, or that the current build lacks.
func TestFixesCountsAVersionThatReachesTheSecurityPocket(t *testing.T) {
	// Run where dpkg orders versions, as on the runners that build the image
	if _, err := exec.LookPath("dpkg"); err != nil {
		t.Skip("dpkg orders Debian versions, and this machine lacks it")
	}
	files := lists(t, map[string][]string{
		"current":  {"libssl3t64:amd64\t3.0.13-0ubuntu3", "curl\t8.5.0-2ubuntu10", "bash\t5.2.21-2ubuntu4", "zlib1g:amd64\t1:1.3.dfsg-3.1ubuntu2", "linux-image-virtual\t7.0.0-38.38", "linux-image-7.0.0-38-generic\t7.0.0-38.38"},
		"new":      {"libssl3t64:amd64\t3.0.13-0ubuntu3.2", "curl\t8.5.0-2ubuntu10.1", "bash\t5.2.21-2ubuntu4", "zlib1g:amd64\t1:1.3.dfsg-3.1ubuntu3", "tzdata\t2025b-0ubuntu0.24.04", "linux-image-virtual\t7.0.0-40.40", "linux-image-7.0.0-40-generic\t7.0.0-40.40"},
		"security": {"libssl3t64\t3.0.13-0ubuntu3.1", "curl\t8.5.0-2ubuntu10.2", "bash\t5.2.21-2ubuntu4", "tzdata\t2025b-0ubuntu0.24.04", "linux-image-virtual\t7.0.0-40.40", "linux-image-7.0.0-40-generic\t7.0.0-40.40"},
	})

	out, err := exec.CommandContext(t.Context(), "bash", filepath.Join(root, "images/vm/fixes.sh"), files["new"], files["current"], files["security"]).Output() //nolint:gosec // the repository's own script reads the lists the test wrote to its temp folder

	// Require each package whose new version reaches a fix the current one lacks, one from -updates among them, and a
	// new kernel by its meta package, whose name stays while the kernel's own package takes a new one
	want := "libssl3t64\t3.0.13-0ubuntu3\t3.0.13-0ubuntu3.2\t3.0.13-0ubuntu3.1\n" +
		"linux-image-virtual\t7.0.0-38.38\t7.0.0-40.40\t7.0.0-40.40\n"
	if err != nil || string(out) != want {
		t.Errorf("fixes.sh = %q, %v, want %q", out, err, want)
	}
}

package ide_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/ide"
	"github.com/agentic-software-engineers/o3s/internal/paths"
)

// Every VS Code run in o3s's instance keeps its user data, its extensions and the data VS Code shares between its
// instances in the instance's own folder, the last of which holds the GitHub sign-in on Windows, so none of the three
// falls back to the user's own VS Code.
func TestTheInstanceRunsVSCodeWithAllThreeFoldersOfItsOwn(t *testing.T) {
	dir := "C:/Users/" + fixture.CageUser + "/AppData/Local/o3s/vscode"

	got := ide.Instance{Dir: dir}.Args("--file-uri", fixture.Host)

	want := []string{
		"--user-data-dir", dir + "/data",
		"--extensions-dir", dir + "/extensions",
		"--shared-data-dir", dir + "/shared",
		"--file-uri", fixture.Host,
	}
	// Report a run that leaves a folder to VS Code's own default
	if !cmp.Equal(got, want) {
		t.Errorf("Args() = %q, want %q", got, want)
	}
}

// Outside WSL, o3s keeps its VS Code instance in the folder it keeps its data in.
func TestLinuxKeepsTheInstanceWithO3sData(t *testing.T) {
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("WSL_DISTRO_NAME", "")
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	got, err := ide.Detect().Instance(t.Context())

	// Report an instance elsewhere
	if want := filepath.ToSlash(filepath.Join(paths.Data(), "vscode")); err != nil || got.Dir != want {
		t.Errorf("Instance() = %+v, %v, want the folder %s", got, err, want)
	}
}

// Under WSL, the instance sits in the Windows user's local app data, as the VS Code beside WSL names it.
func TestWSLKeepsTheInstanceOnTheWindowsSide(t *testing.T) {
	aWindows(t)
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("WSL_DISTRO_NAME", "Ubuntu")

	got, err := ide.Detect().Instance(t.Context())

	// Report an instance elsewhere
	if want := "C:/Users/ubuntu/AppData/Local/o3s/vscode"; err != nil || got.Dir != want {
		t.Errorf("Instance() = %+v, %v, want the folder %s", got, err, want)
	}
}

// aCode fakes the VS Code CLI, which lists the given extensions, fails to install one where fail holds, and notes each
// run in the log it hands back.
func aCode(t *testing.T, extensions string, fail bool) string {
	t.Helper()
	log := filepath.Join(t.TempDir(), "code.log")
	install := ""
	// Fail the install where the test asks for it
	if fail {
		install = `case "$*" in *--install-extension*) echo 'no connection' >&2; exit 1 ;; esac`
	}
	fakes(t, map[string]string{"code": `echo "$*" >> '` + log + `'
` + install + `
case "$*" in *--list-extensions*) printf '` + extensions + `' ;; esac`})
	return log
}

// Open installs Remote-SSH in the instance where the instance lacks it, and leaves an instance that lists it in any
// case as it is, then opens the address in the instance.
func TestOpenPutsRemoteSSHInTheInstanceOnce(t *testing.T) {
	instance := ide.Instance{Dir: t.TempDir()}
	dirs := strings.Join(instance.Args(), " ")
	uri := ide.SSHURI(fixture.VMName+".cage", "o3s.code-workspace")
	tests := []struct {
		name       string
		extensions string
		install    bool
	}{
		{"a fresh instance", "", true},
		{"an instance with other extensions", "golang.go\\n", true},
		{"an instance with Remote-SSH", "golang.go\\nMS-VSCode-Remote.Remote-SSH\\n", false},
	}
	// Check each instance
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			log := aCode(t, tt.extensions, false)

			err := instance.Open(t.Context(), uri)

			data, _ := os.ReadFile(log)
			want := []string{dirs + " --list-extensions"}
			// Expect the install where the instance lacks Remote-SSH
			if tt.install {
				want = append(want, dirs+" --install-extension "+ide.RemoteSSH)
			}
			want = append(want, dirs+" --file-uri "+uri)
			// Report runs other than these
			if got := strings.Split(strings.TrimSpace(string(data)), "\n"); err != nil || !cmp.Equal(got, want) {
				t.Errorf("Open() = %v, ran %q, want %q", err, got, want)
			}
		})
	}
}

// Open names an install of Remote-SSH that fails with what the VS Code CLI said, and opens nothing.
func TestOpenNamesAFailedInstall(t *testing.T) {
	log := aCode(t, "", true)

	err := ide.Instance{Dir: t.TempDir()}.Open(t.Context(), ide.SSHURI(fixture.VMName+".cage", "o3s.code-workspace"))

	data, _ := os.ReadFile(log)
	// Require the failure named and nothing opened
	if err == nil || !strings.Contains(err.Error(), "no connection") || strings.Contains(string(data), "--file-uri") {
		t.Errorf("Open() = %v, ran %s, want the install's failure and nothing opened", err, data)
	}
}

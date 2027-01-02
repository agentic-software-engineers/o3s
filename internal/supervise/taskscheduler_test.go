package supervise_test

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"unicode/utf16"

	"github.com/charmbracelet/x/exp/golden"
	"github.com/google/go-cmp/cmp"

	"github.com/agentic-software-engineers/o3s/internal/fixture"
	"github.com/agentic-software-engineers/o3s/internal/supervise"
)

// taskName is the name the test's home runs by in Task Scheduler.
const taskName = "o3s-host-" + fixture.HomeName

// aTaskScheduler is the Task Scheduler manager of the test's home, its task files in a folder of the test's own, run
// by the stand-in manager, for a user who holds a desktop session.
func aTaskScheduler(t *testing.T) (supervise.TaskScheduler, *commands) {
	t.Helper()
	c := &commands{}
	return supervise.TaskScheduler{
		Service: aWindowsService(), Run: c.run, Tasks: t.TempDir(), Launcher: fixture.Launcher, User: fixture.UserSID,
		Desktop: func(string) (bool, error) { return true, nil },
	}, c
}

// The task runs the home's host process through the launcher at the user's logon, for as long as it lasts, with the
// user's own rights and at the priority of the user's own programs.
func TestTheTaskRunsTheHomesHostProcess(t *testing.T) {
	s := aWindowsService()

	task := supervise.Task(s, fixture.Launcher, fixture.UserSID)

	golden.RequireEqual(t, task)
}

// The task keeps paths and variables with spaces, quotes and the characters XML reserves as they are.
func TestTheTaskQuotesWhatTheLauncherWouldRead(t *testing.T) {
	s := aWindowsService()
	s.Binary = `C:\Program Files\o3s & "tools"\o3s.exe`
	s.Env = []string{`XDG_STATE_HOME=C:\state <dir>\`, `SSL_CERT_FILE=say "hi"`}

	task := supervise.Task(s, `C:\Program Files\o3s\o3sw.exe`, fixture.UserSID)

	golden.RequireEqual(t, task)
}

// A new task is kept among the user's task files as UTF-16 with its byte order mark, the form Task Scheduler reads,
// and registered in place of the earlier one once that one has ended.
func TestInstallRegistersANewTask(t *testing.T) {
	m, c := aTaskScheduler(t)
	c.refused = map[string]bool{"schtasks /Query /TN " + taskName: true}
	path := filepath.Join(m.Tasks, taskName+".xml")

	err := m.Install(t.Context())

	// Stop when the install fails
	if err != nil {
		t.Fatalf("Install = %v", err)
	}
	want := [][]string{
		{"schtasks", "/End", "/TN", taskName},
		{"schtasks", "/Create", "/TN", taskName, "/XML", path, "/F"},
	}
	// Report commands other than the end of the earlier task and the registration of the new one
	if diff := cmp.Diff(want, c.ran); diff != "" {
		t.Errorf("Install ran (-want +got):\n%s", diff)
	}
	// Report a task file other than the task in UTF-16 with its byte order mark
	if got, want := held(t, path), utf16LE(string(supervise.Task(m.Service, fixture.Launcher, fixture.UserSID))); got != want {
		t.Errorf("task file = %q, want %q", got, want)
	}
}

// Install names the desktop sign-in in the very words Reach does, and registers nothing, as the task would never run.
func TestInstallNamesTheDesktopSignInAsReachDoes(t *testing.T) {
	m, c := aTaskScheduler(t)
	m.Desktop = func(string) (bool, error) { return false, nil }

	installed, reached := m.Install(t.Context()), m.Reach(t.Context())

	// Require the same report from both, and no command run
	if installed == nil || reached == nil || installed.Error() != reached.Error() || len(c.ran) != 0 {
		t.Errorf("Install = %v, Reach = %v after %v, want the same report and no command", installed, reached, c.ran)
	}
}

// A registered task that matches the service is left running as it is.
func TestInstallLeavesACurrentTaskAlone(t *testing.T) {
	m, c := aTaskScheduler(t)
	c.refused = map[string]bool{"schtasks /Query /TN " + taskName: true}
	// Stop when the earlier install fails
	if err := m.Install(t.Context()); err != nil {
		t.Fatalf("Setup: Install = %v", err)
	}
	c.ran = nil
	c.refused = nil

	err := m.Install(t.Context())

	want := [][]string{{"schtasks", "/Query", "/TN", taskName}}
	// Require Task Scheduler asked once and nothing replaced
	if diff := cmp.Diff(want, c.ran); err != nil || diff != "" {
		t.Errorf("Install = %v, ran (-want +got):\n%s", err, diff)
	}
}

// Start asks Task Scheduler to run the task.
func TestStartRunsTheTask(t *testing.T) {
	m, c := aTaskScheduler(t)

	err := m.Start(t.Context())

	want := [][]string{{"schtasks", "/Run", "/TN", taskName}}
	// Require the task run by its name
	if diff := cmp.Diff(want, c.ran); err != nil || diff != "" {
		t.Errorf("Start = %v, ran (-want +got):\n%s", err, diff)
	}
}

// Uninstall ends the task, which ends every process the launcher started, deletes it from Task Scheduler and removes
// its file.
func TestUninstallEndsAndDeletesTheTask(t *testing.T) {
	m, c := aTaskScheduler(t)
	path := filepath.Join(m.Tasks, taskName+".xml")
	// Stop when the task file fails to appear
	if err := os.WriteFile(path, []byte("task"), 0o600); err != nil {
		t.Fatalf("Setup: %v", err)
	}

	err := m.Uninstall(t.Context())

	want := [][]string{
		{"schtasks", "/Query", "/TN", taskName},
		{"schtasks", "/End", "/TN", taskName},
		{"schtasks", "/Delete", "/TN", taskName, "/F"},
	}
	// Require the task ended and deleted
	if diff := cmp.Diff(want, c.ran); err != nil || diff != "" {
		t.Errorf("Uninstall = %v, ran (-want +got):\n%s", err, diff)
	}
	// Report a task file left behind
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("task file after Uninstall: %v, want it removed", err)
	}
}

// Uninstall takes a task Task Scheduler lacks as removed.
func TestUninstallTakesAMissingTaskAsRemoved(t *testing.T) {
	m, c := aTaskScheduler(t)
	c.refused = map[string]bool{"schtasks /Query /TN " + taskName: true}

	err := m.Uninstall(t.Context())

	want := [][]string{{"schtasks", "/Query", "/TN", taskName}}
	// Require only the question
	if diff := cmp.Diff(want, c.ran); err != nil || diff != "" {
		t.Errorf("Uninstall = %v, ran (-want +got):\n%s", err, diff)
	}
}

// aWindowsService is the service of the test's home on a Windows host.
func aWindowsService() supervise.Service {
	return supervise.Service{
		Name:   fixture.HomeName,
		Binary: fixture.WindowsBinary,
		Env:    []string{"XDG_STATE_HOME=" + fixture.WindowsStateDir},
		Output: fixture.WindowsStateDir + `\o3s\homes\` + fixture.HomeName + `\host.out`,
	}
}

// utf16LE is the text in UTF-16 little endian after its byte order mark.
func utf16LE(s string) string {
	b := []byte{0xff, 0xfe}
	// Encode every unit
	for _, u := range utf16.Encode([]rune(s)) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return string(b)
}

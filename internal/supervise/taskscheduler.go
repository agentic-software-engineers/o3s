package supervise

import (
	"bytes"
	"context"
	"encoding/binary"
	"path/filepath"
	"text/template"
	"unicode/utf16"
)

// taskTemplate is the Task Scheduler task of a home's host process: it runs the launcher at the user's logon, with the
// user's own rights, at the priority of the user's own programs and for as long as the launcher lasts. A run asked
// while an instance still ends takes its place, so a start goes ahead at once.
var taskTemplate = template.Must(template.New("task").Funcs(template.FuncMap{"arg": cmdlineArg, "xml": escapeXML}).Parse(`<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Description>o3s host process of the home {{.Name | xml}}</Description>
    <Documentation>https://github.com/agentic-software-engineers/o3s</Documentation>
  </RegistrationInfo>
  <Triggers>
    <LogonTrigger>
      <Enabled>true</Enabled>
      <UserId>{{.User | xml}}</UserId>
    </LogonTrigger>
  </Triggers>
  <Principals>
    <Principal id="Author">
      <UserId>{{.User | xml}}</UserId>
      <LogonType>InteractiveToken</LogonType>
      <RunLevel>LeastPrivilege</RunLevel>
    </Principal>
  </Principals>
  <Settings>
    <AllowHardTerminate>true</AllowHardTerminate>
    <AllowStartOnDemand>true</AllowStartOnDemand>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <Enabled>true</Enabled>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <MultipleInstancesPolicy>StopExisting</MultipleInstancesPolicy>
    <Priority>5</Priority>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>{{arg .Launcher | xml}}</Command>
      <Arguments>{{.Arguments | xml}}</Arguments>
    </Exec>
  </Actions>
</Task>
`))

// TaskScheduler runs a home's host process as a task of the user's own in Task Scheduler, through the launcher that
// sets its variables, keeps its output and runs it again after a failure. The task's file is kept among the user's
// task files, so a task that matches stays as it is.
type TaskScheduler struct {
	// Service is the home's host process.
	Service Service
	// Run runs schtasks.
	Run Runner
	// Tasks is the folder of the task files o3s registered.
	Tasks string
	// Launcher is the windowless launcher beside the o3s binary.
	Launcher string
	// User is the security identifier of the account the task runs as.
	User string
	// Desktop reports whether a user, by security identifier, holds a desktop session, the one the task runs in.
	Desktop func(user string) (bool, error)
}

// Task renders the service's Task Scheduler task, which the launcher runs as the user.
func Task(s Service, launcher, user string) []byte {
	var b bytes.Buffer
	_ = taskTemplate.Execute(&b, struct {
		Service
		Launcher, User, Arguments string
	}{s, launcher, user, CommandLine(LaunchOf(s).Flags())})
	return b.Bytes()
}

// Install keeps the task among the user's task files and registers it with Task Scheduler in place of the earlier
// task, once that one has ended. A task that matches and is registered stays as it is.
func (m TaskScheduler) Install(ctx context.Context) error {
	// Name the desktop sign-in where the task would never run
	if err := m.Reach(ctx); err != nil {
		return err
	}
	task := encodeUTF16(Task(m.Service, m.Launcher, m.User))
	// Leave a task that matches the service and is registered as it is
	if current(m.path(), task) && m.Installed(ctx) {
		return nil
	}
	// Hand back a task file that fails to write
	if err := write(m.path(), task); err != nil {
		return err
	}
	_, _ = m.Run(ctx, "schtasks", "/End", "/TN", m.name())
	_, err := m.Run(ctx, "schtasks", "/Create", "/TN", m.name(), "/XML", m.path(), "/F")
	return err
}

// Installed reports whether Task Scheduler holds the task.
func (m TaskScheduler) Installed(ctx context.Context) bool {
	_, err := m.Run(ctx, "schtasks", "/Query", "/TN", m.name())
	return err == nil
}

// Start asks Task Scheduler to run the task, in place of an instance that still runs.
func (m TaskScheduler) Start(ctx context.Context) error {
	_, err := m.Run(ctx, "schtasks", "/Run", "/TN", m.name())
	return err
}

// Uninstall ends the task, which ends every process its launcher started, deletes it from Task Scheduler and removes
// its file. A task Task Scheduler lacks counts as removed.
func (m TaskScheduler) Uninstall(ctx context.Context) error {
	// End and delete the task where Task Scheduler holds it
	if m.Installed(ctx) {
		_, _ = m.Run(ctx, "schtasks", "/End", "/TN", m.name())
		// Hand back a task Task Scheduler keeps
		if _, err := m.Run(ctx, "schtasks", "/Delete", "/TN", m.name(), "/F"); err != nil {
			return err
		}
	}
	return remove(m.path())
}

// name is the task's name, one for each home.
func (m TaskScheduler) name() string {
	return "o3s-host-" + m.Service.Name
}

// path is the task's file among the user's task files.
func (m TaskScheduler) path() string {
	return filepath.Join(m.Tasks, m.name()+".xml")
}

// encodeUTF16 is the text in UTF-16 little endian after its byte order mark, the form Task Scheduler reads a task in.
func encodeUTF16(text []byte) []byte {
	b := []byte{0xff, 0xfe}
	// Encode every unit
	for _, u := range utf16.Encode([]rune(string(text))) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return b
}

package supervise

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// BindChildren puts this process in a job that ends every process in it once the job's last handle closes, which the
// programs it starts and theirs join, so the whole tree ends with the launcher, as a systemd unit's cgroup does.
func BindChildren() error {
	job, err := windows.CreateJobObject(nil, nil)
	// Hand back a job that fails to appear
	if err != nil {
		return fmt.Errorf("create the launcher's job: %w", err)
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	// Hand back a job that keeps its processes past its end
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		_ = windows.CloseHandle(job)
		return fmt.Errorf("set the launcher's job to end its processes: %w", err)
	}
	// Hand back a launcher that stays outside its job
	if err := windows.AssignProcessToJobObject(job, windows.CurrentProcess()); err != nil {
		_ = windows.CloseHandle(job)
		return fmt.Errorf("join the launcher's job: %w", err)
	}
	return nil
}

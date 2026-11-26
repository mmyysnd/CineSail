package transcode

import (
	"io"
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

type processGroup struct{ job windows.Handle }

func setupProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_NO_WINDOW | windows.BELOW_NORMAL_PRIORITY_CLASS}
}

func attachGroup(cmd *exec.Cmd) processGroup {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return processGroup{}
	}
	limit := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limit.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	_, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limit)), uint32(unsafe.Sizeof(limit)))
	if err == nil {
		var handle windows.Handle
		handle, err = windows.OpenProcess(windows.PROCESS_TERMINATE|windows.PROCESS_SET_QUOTA, false, uint32(cmd.Process.Pid))
		if err == nil {
			err = windows.AssignProcessToJobObject(job, handle)
			_ = windows.CloseHandle(handle)
		}
	}
	if err != nil {
		_ = windows.CloseHandle(job)
		return processGroup{}
	}
	return processGroup{job: job}
}

func (group processGroup) release() {
	if group.job != 0 {
		_ = windows.CloseHandle(group.job)
	}
}

func (processGroup) pause(_ *exec.Cmd, _ bool) {}

func (group processGroup) stop(cmd *exec.Cmd, stdin io.WriteCloser) {
	if stdin == nil {
		group.kill(cmd)
		return
	}
	_, _ = io.WriteString(stdin, "q\n")
	_ = stdin.Close()
}

func (group processGroup) kill(cmd *exec.Cmd) {
	if group.job != 0 {
		_ = windows.TerminateJobObject(group.job, 1)
	}
	_ = cmd.Process.Kill()
}

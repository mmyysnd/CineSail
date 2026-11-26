//go:build !windows

package transcode

import (
	"io"
	"os/exec"
	"runtime"
	"syscall"

	"golang.org/x/sys/unix"
)

type processGroup struct{}

func attachGroup(cmd *exec.Cmd) processGroup {
	_ = unix.Setpriority(unix.PRIO_PROCESS, cmd.Process.Pid, 5)
	return processGroup{}
}

func (processGroup) release() {}

func (processGroup) pause(cmd *exec.Cmd, paused bool) {
	if runtime.GOOS != "linux" {
		return
	}
	signal := syscall.SIGCONT
	if paused {
		signal = syscall.SIGSTOP
	}
	_ = syscall.Kill(-cmd.Process.Pid, signal)
}

func (processGroup) stop(cmd *exec.Cmd, _ io.WriteCloser) {
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
}

func (processGroup) kill(cmd *exec.Cmd) {
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}

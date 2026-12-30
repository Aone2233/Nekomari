//go:build !windows

package child_process

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// isolate gives a child a process group of its own, for killTree.
func isolate(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// killTree ends a running child and what it started. A shell that is killed alone leaves
// its command running, which also keeps the output open that the host waits for.
func killTree(cmd *exec.Cmd) error {
	err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	if errors.Is(err, syscall.ESRCH) {
		return os.ErrProcessDone
	}
	return err
}

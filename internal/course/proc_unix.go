//go:build !windows

package course

import (
	"errors"
	"os/exec"
	"syscall"
)

// interruptible puts the check in its own process group, and makes cancelling
// send SIGINT to the whole group, as Ctrl-C in a terminal does. Signalling
// bash alone is not enough: while it waits for a foreground command (docker
// build, sleep) it ignores the signal until that command ends, and then
// carries on if the command did not die from it. With the group interrupted,
// the command stops and bash runs the cleanup trap.
// processAlive reports whether a process with this PID runs. EPERM means it
// runs as another user.
func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func interruptible(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGINT)
	}
}

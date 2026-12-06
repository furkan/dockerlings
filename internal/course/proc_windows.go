//go:build windows

package course

import (
	"os/exec"
	"syscall"
)

// stillActive is the exit code Windows reports for a running process.
const stillActive = 259

// processAlive reports whether a process with this PID runs.
func processAlive(pid int) bool {
	h, err := syscall.OpenProcess(syscall.PROCESS_QUERY_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	var code uint32
	if syscall.GetExitCodeProcess(h, &code) != nil {
		return true
	}
	return code == stillActive
}

// interruptible: Windows cannot send Ctrl-C to another process group from
// here, so a cancelled check is killed and its cleanup trap does not run.
func interruptible(cmd *exec.Cmd) {
	cmd.Cancel = func() error { return cmd.Process.Kill() }
}

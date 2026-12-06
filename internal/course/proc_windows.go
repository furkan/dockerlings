//go:build windows

package course

import "os/exec"

// interruptible: Windows cannot send Ctrl-C to another process group from
// here, so a cancelled check is killed and its cleanup trap does not run.
func interruptible(cmd *exec.Cmd) {
	cmd.Cancel = func() error { return cmd.Process.Kill() }
}

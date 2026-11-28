//go:build !windows

package pub

import (
	"os/exec"
	"syscall"
)

// configureProcessGroup runs the command in its own process group and makes a
// cancellation kill the whole group, so git or dart children do not outlive an
// interrupted verify-remote.
func configureProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}

//go:build unix

package vault

import (
	"os/exec"
	"syscall"
)

// killGroup makes cancelling cmd also kill what its shell started.
func killGroup(cmd *exec.Cmd) {
	// Not Setsid: op remembers an approval by terminal session, and would ask for
	// every command.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}

//go:build unix

package execx

import (
	"os/exec"
	"syscall"
)

// isolate puts the tool in its own process group, so Ctrl-C reaches AKSLab only
// and the tool gets exactly one orderly interrupt.
func isolate(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGINT) }
}

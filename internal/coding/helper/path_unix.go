//go:build unix

package helper

import (
	"os/exec"
	"syscall"
)

// ownSession keeps an interactive shell away from the terminal of the server, which would stop the server.
// What the files of the shell started ends with it.
func ownSession(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}

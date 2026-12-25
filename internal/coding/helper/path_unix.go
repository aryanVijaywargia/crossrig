//go:build unix

package helper

import (
	"os/exec"
	"syscall"
)

// ownSession keeps an interactive shell away from the terminal of the server, which would stop the server.
func ownSession(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

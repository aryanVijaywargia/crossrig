//go:build !unix

package helper

import "os/exec"

// ownSession does nothing here: no agent starts on this system.
func ownSession(*exec.Cmd) {}

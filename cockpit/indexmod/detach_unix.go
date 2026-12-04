//go:build unix

package indexmod

import (
	"os/exec"
	"syscall"
)

// detach lets `cockpit index flush` outlive the command that starts it, in a session of its own.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

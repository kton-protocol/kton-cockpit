//go:build unix

package sessionmod

import (
	"errors"
	"os/exec"
	"syscall"
)

func alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// detach lets a command outlive the hook that starts it.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

// writable: this process may write dir (a window mounts an instance read-only).
func writable(dir string) bool { return syscall.Access(dir, 2) == nil } // 2: W_OK

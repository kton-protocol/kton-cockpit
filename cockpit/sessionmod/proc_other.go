//go:build !unix

package sessionmod

import (
	"errors"
	"os"
	"os/exec"
)

// The module runs tmux, so it is meant for unix machines; elsewhere it builds, and a process counts as alive
// when the system finds it.
func alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	_, err := os.FindProcess(pid)
	return err == nil
}

func detach(*exec.Cmd) {}

func writable(string) bool { return true }

func where(int) string { return "" }

// lockFile locks nothing here: the module's kept wakes are serialised on unix machines only.
func lockFile(string) (func(), error) { return func() {}, nil }

func cmdline(int) (string, bool) { return "", false }

// signalLocal sends nothing here: the sweep ends a view's process on unix machines only.
func signalLocal(pid int, sig string) error {
	return errors.New("signal " + sig + ": not on this system")
}

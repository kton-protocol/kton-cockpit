//go:build windows

package oxigraph

import (
	"os"
	"os/exec"
	"syscall"
)

// detachProcess starts the daemon detached from the console of the command that starts it, in a process group of
// its own, so it outlives that command.
func detachProcess(cmd *exec.Cmd) {
	const detachedProcess = 0x00000008
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | detachedProcess}
}

func pidAlive(pid int) bool {
	p, err := os.FindProcess(pid) // opens the process: fails when there is none
	if err != nil {
		return false
	}
	p.Release()
	return true
}

// signalStop has no gentler signal than a kill on Windows.
func signalStop(pid int) error { return killPID(pid) }

func killPID(pid int) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return nil
	}
	defer p.Release()
	return p.Kill()
}

// processArgs cannot read another process's command line here.
func processArgs(int) (string, bool) { return "", false }

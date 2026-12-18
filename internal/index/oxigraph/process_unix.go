//go:build unix

package oxigraph

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

// detachProcess starts the daemon in a session of its own, so it outlives the command that starts it and a signal to
// that command's terminal does not reach it.
func detachProcess(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

func pidAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func signalStop(pid int) error { return syscall.Kill(pid, syscall.SIGTERM) }

func killPID(pid int) error { return syscall.Kill(pid, syscall.SIGKILL) }

// processArgs is pid's command line, its arguments joined by spaces with one at either end; ok is false where it
// cannot be read. A zombie's is empty.
func processArgs(pid int) (string, bool) {
	if runtime.GOOS == "linux" {
		b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
		if err != nil {
			return "", true // no such process
		}
		return " " + string(bytes.ReplaceAll(bytes.TrimRight(b, "\x00"), []byte{0}, []byte{' '})) + " ", true
	}
	out, err := exec.Command("ps", "-o", "args=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return "", true // ps finds no such process
	}
	return " " + strings.TrimSpace(string(out)) + " ", true
}
